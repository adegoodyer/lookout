// Package cli holds overwatch's commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	nethttp "net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/boardsync"
	"github.com/adegoodyer/overwatch/internal/config"
	"github.com/adegoodyer/overwatch/internal/http"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
	"github.com/adegoodyer/overwatch/internal/selfcheck"
	"github.com/adegoodyer/overwatch/internal/version"
)

// shutdownTimeout is how long in-flight requests get after SIGTERM; Docker's stop timeout must be longer.
const shutdownTimeout = 20 * time.Second

// New returns the root command.
func New(v version.Info) *cobra.Command {
	root := &cobra.Command{
		Use:           "overwatch",
		Short:         "A live, read-only board over the docs in your repos and their worktrees",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.AddCommand(serveCmd(v), versionCmd(v), healthcheckCmd(os.Getenv), checkCmd(os.Getenv))
	return root
}

func versionCmd(v version.Info) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the release and commit",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, _ []string) {
			fmt.Fprintln(cmd.OutOrStdout(), v.String())
		},
	}
}

// checkCmd validates the settings and overwatch.yaml - the one named, or OVERWATCH_CONFIG - then the setup it describes.
func checkCmd(getenv func(string) string) *cobra.Command {
	var events bool
	var wait time.Duration
	cmd := &cobra.Command{
		Use:   "check [overwatch.yaml]",
		Short: "Check overwatch's settings, its config file and the setup: repos, mounts, file events, sync targets",
		Long: `Check overwatch's settings and its config file - every problem, with its line - then what the config
describes: each repo it can read and why not, whether repos are mounted at the same path as on your machine,
whether file events can arrive and whether the sync targets answer. It changes nothing. With --events it waits
for a file event while you save a doc. The exit code is 1 when anything is a problem; warnings leave it 0.`,
		Args:          cobra.MaximumNArgs(1),
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load(getenv)
			if err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "overwatch:", err)
				return err
			}
			var allowed []string
			for _, p := range cfg.AllowedHosts {
				allowed = append(allowed, net.JoinHostPort(p.Host, p.Port))
			}
			fmt.Fprintf(cmd.OutOrStdout(), "ok: listening on %s, answering %s\n", cfg.Listen, strings.Join(allowed, ", "))
			if cfg.Token != "" {
				fmt.Fprintln(cmd.OutOrStdout(), "ok: an access token is asked for on every request (OVERWATCH_TOKEN_FILE)")
			}
			file := cfg.ConfigFile
			if len(args) == 1 {
				file = args[0]
			}
			if file == "" {
				fmt.Fprintln(cmd.OutOrStdout(), "no config checked - name a file, or set OVERWATCH_CONFIG")
				return nil
			}
			rc, err := loadRepos(file)
			if err != nil {
				fmt.Fprintln(cmd.OutOrStdout(), err)
				err = fmt.Errorf("%s has problems", file)
				fmt.Fprintln(cmd.ErrOrStderr(), "overwatch:", err)
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "ok: %s - %d repo(s): %s; %d sync target(s)\n", file, len(rc.Repos), strings.Join(repoNames(rc), ", "), len(rc.Targets))
			o := selfcheck.Options{}
			if events {
				o.Events = wait
			}
			report := selfcheck.Run(cmd.Context(), rc, o)
			for _, l := range report.Lines {
				fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", l.Level, l.Text)
			}
			if report.Failed() {
				err := errors.New("the setup has problems")
				fmt.Fprintln(cmd.ErrOrStderr(), "overwatch:", err)
				return err
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&events, "events", false, "wait for a file event while you save a doc")
	cmd.Flags().DurationVar(&wait, "wait", 30*time.Second, "how long --events waits")
	return cmd
}

// loadRepos reads overwatch.yaml, returning every problem as one error, a line each.
func loadRepos(file string) (*repoconfig.Config, error) {
	rc, problems := repoconfig.Load(file)
	if problems != nil {
		return nil, problems
	}
	return rc, nil
}

func repoInfo(rc *repoconfig.Config) []http.RepoInfo {
	out := make([]http.RepoInfo, len(rc.Repos))
	for i, r := range rc.Repos {
		out[i] = http.RepoInfo{Name: r.Name, Path: r.Path}
	}
	return out
}

// targetInfo is each sync target by its host - About never shows a token or a full URL
func targetInfo(rc *repoconfig.Config) []http.TargetInfo {
	out := make([]http.TargetInfo, len(rc.Targets))
	for i, t := range rc.Targets {
		host := t.URL
		if u, err := url.Parse(t.URL); err == nil {
			host = u.Host
		}
		out[i] = http.TargetInfo{Name: t.Name, Host: host}
	}
	return out
}

func repoNames(rc *repoconfig.Config) []string {
	names := make([]string, len(rc.Repos))
	for i, r := range rc.Repos {
		names[i] = r.Name
	}
	return names
}

// healthcheckCmd asks the running server's /healthz, for Docker's HEALTHCHECK: the distroless image has no curl.
func healthcheckCmd(getenv func(string) string) *cobra.Command {
	return &cobra.Command{
		Use:   "healthcheck",
		Short: "Exit 0 when the server on this machine answers /healthz, 1 when it doesn't",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := config.Load(getenv)
			if err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "overwatch:", err)
				return err
			}
			if err := healthcheck(cmd.Context(), "127.0.0.1:"+cfg.Port(), hostHeader(cfg)); err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "overwatch: unhealthy:", err)
				return err
			}
			return nil
		},
	}
}

// hostHeader is a Host the server answers: every allowed host is on this machine, so the first will do.
func hostHeader(cfg config.Config) string {
	p := cfg.AllowedHosts[0]
	port := p.Port
	if port == "*" {
		port = cfg.Port()
	}
	return net.JoinHostPort(p.Host, port)
}

func healthcheck(ctx context.Context, addr, host string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := nethttp.NewRequestWithContext(ctx, nethttp.MethodGet, "http://"+addr+"/healthz", nil)
	if err != nil {
		return err
	}
	req.Host = host
	res, err := nethttp.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != nethttp.StatusOK {
		return fmt.Errorf("/healthz answered %d", res.StatusCode)
	}
	return nil
}

func serveCmd(v version.Info) *cobra.Command {
	return &cobra.Command{
		Use:   "serve",
		Short: "Run the web server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
			cfg, err := config.Load(os.Getenv)
			if err != nil {
				// a bad setting stops the start, naming the variable - never a half-configured server
				log.Error("config", "error", err.Error())
				fmt.Fprintln(cmd.ErrOrStderr(), "overwatch:", err)
				return err
			}
			if cfg.ConfigFile == "" {
				err := errors.New("OVERWATCH_CONFIG: required - the path of overwatch.yaml, which names the repos to read")
				log.Error("config", "error", err.Error())
				fmt.Fprintln(cmd.ErrOrStderr(), "overwatch:", err)
				return err
			}
			rc, err := loadRepos(cfg.ConfigFile)
			if err != nil {
				// every problem, with its line - the log gets the count only, as the file names local paths
				fmt.Fprintf(cmd.ErrOrStderr(), "overwatch: OVERWATCH_CONFIG doesn't load:\n%v\n", err)
				log.Error("config", "error", "OVERWATCH_CONFIG doesn't load - see overwatch check")
				return errors.New("OVERWATCH_CONFIG doesn't load")
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, syscall.SIGINT)
			defer stop()
			return serve(ctx, cfg, rc, v, log)
		},
	}
}

func serve(ctx context.Context, cfg config.Config, rc *repoconfig.Config, v version.Info, log *slog.Logger) error {
	start := time.Now()
	live := board.NewLive(rc, cfg.Poll, log)
	sync := boardsync.New(boardsync.Options{Config: rc, Boards: live, Self: cfg.URL, Log: log, Changed: live.Touch})
	b := live.Current()
	log.Info("board built", "projects", len(b.Projects), "warnings", len(b.Warnings), "ms", time.Since(start).Milliseconds())
	opts := http.Options{Version: v, Log: log, AllowedHosts: cfg.AllowedHosts, Footer: rc.Footer, Token: cfg.Token,
		Boards: live, Images: live, Statuses: rc.Vocabulary.Statuses, Yours: rc.Vocabulary.Yours, RepoInfo: repoInfo(rc), Targets: targetInfo(rc)}
	if sync != nil { // a nil *Service in the interface wouldn't be nil
		opts.Sync = sync
	}
	s, err := http.New(opts)
	if err != nil {
		log.Error("start", "error", err.Error())
		return err
	}
	srv := newHTTPServer(cfg.Listen, s.Handler())
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		log.Error("listen", "error", err.Error())
		return err
	}
	log.Info("serving", "addr", cfg.Listen, "version", v.Release, "commit", v.Commit, "repos", len(rc.Repos))

	go live.Run(ctx)
	if sync != nil {
		go sync.Run(ctx)
	}
	errs := make(chan error, 1)
	go func() { errs <- srv.Serve(ln) }()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	s.ShutDown()
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		return err
	}
	if err := <-errs; err != nil && !errors.Is(err, nethttp.ErrServerClosed) {
		return err
	}
	return nil
}

// newHTTPServer never ships the zero-value server: every timeout is set. The live stream lifts them for its own
// route.
func newHTTPServer(addr string, h nethttp.Handler) *nethttp.Server {
	return &nethttp.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
}
