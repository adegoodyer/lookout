package boardsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/adegoodyer/overwatch/internal/repoconfig"
)

// client makes the three requests to one target.
type client struct {
	target  repoconfig.Target
	http    *http.Client
	timeout time.Duration
}

func newClient(t repoconfig.Target, timeout time.Duration) *client {
	return &client{target: t, timeout: timeout, http: &http.Client{Timeout: timeout,
		// following one would send the token to an address nobody configured
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// failure is a request that didn't work. Its text is for the project's page; the log gets only kind, because a
// receiver's message can quote the docs.
type failure struct {
	kind   string        // for the log and the metric's story: unreachable, timeout, token, 422
	text   string        // for people
	target bool          // the target is at fault, not this board: every request to it waits
	wait   time.Duration // how long the target asked for, if it did
	gone   bool          // the target doesn't keep this board
}

func (f *failure) Error() string { return f.text }

// result is the answer to a PUT.
type result struct {
	Changed bool   `json:"changed"`
	URL     string `json:"url"`
}

type listed struct {
	Boards []struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	} `json:"boards"`
}

func (c *client) put(ctx context.Context, id string, body []byte, export bool) (result, *failure) {
	var r result
	f := c.do(ctx, http.MethodPut, "/boards/"+id, body, !export, &r)
	r.URL = webURL(r.URL)
	return r, f
}

// list is the boards the target keeps, by id, with each one's page.
func (c *client) list(ctx context.Context) (map[string]string, *failure) {
	var l listed
	if f := c.do(ctx, http.MethodGet, "/boards", nil, false, &l); f != nil {
		return nil, f
	}
	out := map[string]string{}
	for _, b := range l.Boards {
		out[b.ID] = webURL(b.URL)
	}
	return out, nil
}

func (c *client) stop(ctx context.Context, id string) *failure {
	return c.do(ctx, http.MethodDelete, "/boards/"+id, nil, false, nil)
}

// webURL keeps an address a page can link to and drops anything else.
func webURL(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return s
}

// token is read for every request, so a replaced one works without a restart.
func (c *client) token() (string, *failure) {
	b, err := os.ReadFile(c.target.TokenFile)
	t := strings.TrimSpace(string(b))
	switch {
	case err != nil:
		return "", &failure{kind: "token", target: true, text: "Overwatch can't read the token file for " + c.target.Name + " - overwatch check says why"}
	case t == "" || strings.ContainsFunc(t, func(r rune) bool { return r <= ' ' || r > '~' }):
		return "", &failure{kind: "token", target: true, text: "the token file for " + c.target.Name + " doesn't hold a token"}
	}
	return t, nil
}

func (c *client) do(ctx context.Context, method, path string, body []byte, sync bool, into any) *failure {
	token, f := c.token()
	if f != nil {
		return f
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.target.URL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return &failure{kind: "url", target: true, text: "the address of " + c.target.Name + " isn't one Overwatch can use"}
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json, application/problem+json")
	req.Header.Set("User-Agent", "overwatch")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if sync {
		req.Header.Set("If-Match", "*")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return c.unreachable(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody))
	if err != nil {
		return c.unreachable(err)
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		if into == nil {
			return nil
		}
		if err := json.Unmarshal(raw, into); err != nil {
			return &failure{kind: "answer", target: true, text: c.target.Name + " answered with something that isn't board-sync - is its url right?"}
		}
		return nil
	}
	return c.refused(res, raw, token)
}

func (c *client) unreachable(err error) *failure {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return &failure{kind: "timeout", target: true, text: fmt.Sprintf("%s didn't answer within %s", c.target.Name, c.timeout)}
		}
		err = ue.Err // without the address, which holds the project's name
	}
	return &failure{kind: "unreachable", target: true, text: "Overwatch can't reach " + c.target.Name + " (" + reason(err) + ")"}
}

// reason is the part of a network error that means something to a person: "connection refused", not the dial and its port.
func reason(err error) string {
	var no syscall.Errno
	var dns *net.DNSError
	switch {
	case errors.As(err, &no):
		return no.Error()
	case errors.As(err, &dns):
		return "its name isn't found"
	}
	return err.Error()
}

// refused explains an answer that isn't a success, in the receiver's words when it gave any.
func (c *client) refused(res *http.Response, raw []byte, token string) *failure {
	code := res.StatusCode
	f := &failure{kind: strconv.Itoa(code), target: code >= 500 || code < 400 || code == http.StatusUnauthorized || code == http.StatusForbidden ||
		code == http.StatusNotFound || code == http.StatusTooManyRequests}
	var problem struct {
		Detail string `json:"detail"`
	}
	_ = json.Unmarshal(raw, &problem)
	// a careless receiver could quote the token back
	detail := short(strings.ReplaceAll(problem.Detail, token, "[token]"), 300)
	switch {
	case code < 400:
		f.text = fmt.Sprintf("%s answered with a redirect, which Overwatch doesn't follow - is its url right?", c.target.Name)
		return f
	case code == http.StatusUnauthorized:
		f.text = c.target.Name + " refused the token - it may have been revoked"
	case code == http.StatusPreconditionFailed:
		f.gone = true
		f.text = c.target.Name + " doesn't keep this board any more"
	case code == http.StatusTooManyRequests:
		f.wait = retryAfter(res.Header.Get("Retry-After"))
		f.text = c.target.Name + " asked Overwatch to wait"
	default:
		f.text = fmt.Sprintf("%s answered %d", c.target.Name, code)
	}
	if detail != "" {
		f.text += ": " + detail
	}
	return f
}

// retryAfter reads the header's seconds or date, up to an hour.
func retryAfter(h string) time.Duration {
	var d time.Duration
	if n, err := strconv.Atoi(h); err == nil {
		d = time.Duration(min(n, 3600)) * time.Second
	} else if t, err := http.ParseTime(h); err == nil {
		d = time.Until(t)
	}
	return min(max(d, 0), time.Hour)
}
