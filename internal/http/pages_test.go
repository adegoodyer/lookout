package http

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"

	"github.com/adegoodyer/overwatch/internal/board"
	"github.com/adegoodyer/overwatch/internal/hosts"
	"github.com/adegoodyer/overwatch/internal/repoconfig"
	"github.com/adegoodyer/overwatch/internal/version"
)

// pagesServer serves a board built from a made-up repo: the parser tests' ledger, a diagram pair and a second
// project, in a repo go-git makes - so no git binary is needed.
func pagesServer(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	if _, err := git.PlainInit(root, false); err != nil {
		t.Fatal(err)
	}
	copyFile := func(from, to string) {
		b, err := os.ReadFile(filepath.Join("../docs/testdata", from))
		if err != nil {
			t.Fatal(err)
		}
		writeTo(t, filepath.Join(root, to), string(b))
	}
	copyFile("README.md", "apps/ledger/README.md")
	copyFile("01-specification.md", "apps/ledger/docs/01-specification.md")
	copyFile("02-user-acceptance-tests.md", "apps/ledger/docs/02-user-acceptance-tests.md")
	copyFile("03-roadmap.md", "apps/ledger/docs/03-roadmap.md")
	copyFile("adr/0002-authentik.md", "apps/ledger/docs/adr/0002-authentik.md")
	copyFile("adr/0003-github-sign-in.md", "apps/ledger/docs/adr/0003-github-sign-in.md")
	writeTo(t, filepath.Join(root, "apps/ledger/docs/adr/0004-diagram.md"), "# 0004 - The architecture\n\n- Status: proposed\n\n<picture>\n  <source media=\"(prefers-color-scheme: dark)\" srcset=\"../diagrams/arch-dark.svg\">\n  <img alt=\"The architecture\" src=\"../diagrams/arch-light.svg\">\n</picture>\n\nSee the [roadmap](../03-roadmap.md#design).\n")
	writeTo(t, filepath.Join(root, "apps/ledger/docs/diagrams/arch-light.svg"), `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	writeTo(t, filepath.Join(root, "apps/ledger/docs/diagrams/arch-dark.svg"), `<svg xmlns="http://www.w3.org/2000/svg"/>`)
	writeTo(t, filepath.Join(root, "apps/certs/README.md"), "# certs\n\nStatus: **live** - since May\n")
	cfg := &repoconfig.Config{Vocabulary: repoconfig.DefaultVocabulary, Repos: []repoconfig.Repo{{Name: "example", Path: root,
		DefaultBranch: "master", Projects: "apps/*", Docs: repoconfig.DefaultDocs,
		FileLink: "https://example.com/you/example/blob/master/{path}#L{line}"}}}
	live := board.NewLive(cfg, 0, slog.New(slog.DiscardHandler))
	allowed, _ := hosts.Parse(hosts.DefaultAllowed)
	s, err := New(Options{Version: version.Info{Release: "test", Commit: "test"}, Log: slog.New(slog.DiscardHandler), AllowedHosts: allowed,
		Web: testWeb(t), Boards: live, Images: live, Statuses: repoconfig.DefaultVocabulary.Statuses,
		RepoInfo: []RepoInfo{{Name: "example", Path: "/home/you/src/example"}}, Targets: []TargetInfo{{Name: "board", Host: "board.example.com"}}})
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

func writeTo(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func contains(t *testing.T, where, body string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(body, w) {
			t.Errorf("%s lacks %q", where, w)
		}
	}
}

// UAT 1.3: every project is listed with its status; the counts match the docs.
func TestOverview(t *testing.T) {
	s, _ := pagesServer(t)
	w := get(t, s, "localhost:8686", "/projects")
	if w.Code != 200 {
		t.Fatalf("overview: %d", w.Code)
	}
	body := w.Body.String()
	contains(t, "the overview", body,
		`href="/p/example/ledger"`, `href="/p/example/certs"`,
		`<span class="pill s-building">building</span>`, `<span class="pill s-live">live</span>`,
		"3 / 5",  // roadmap steps done, the fixture's own count
		"4 / 7",  // criteria ticked, N/A counted
		"1 open", // the one question left
		"1 proposed")
	// filtered by status: only the live one
	body = get(t, s, "localhost:8686", "/projects?status=live").Body.String()
	if strings.Contains(body, `href="/p/example/ledger"`) || !strings.Contains(body, `href="/p/example/certs"`) || !strings.Contains(body, "1 of 2 shown") {
		t.Error("the status filter didn't filter")
	}
}

// UAT 1.5: a project page shows the facts, progress per phase, open questions and decision records, and each doc
// rendered on its tab. UAT 1.11: open on GitHub at the line.
func TestProjectPage(t *testing.T) {
	s, _ := pagesServer(t)
	body := get(t, s, "localhost:8686", "/p/example/ledger").Body.String()
	contains(t, "the project page", body,
		"<dd>personal service</dd>",
		`<span class="ph-id">1a</span> <span class="ph-title">Skeleton and Boards (v0.1) <span class="pill acc">current</span></span>`,
		"Publish on 8686?",
		`href="/p/example/ledger/doc/adr-0003"`, "GitHub and Google sign-in",
		`href="/p/example/ledger/doc/roadmap"`, `href="/p/example/ledger/doc/spec"`,
		`href="https://example.com/you/example/blob/master/apps/ledger/docs/03-roadmap.md#L13"`)
	if get(t, s, "localhost:8686", "/p/example/nope").Code != 404 {
		t.Error("a missing project or version should be 404")
	}
}

// UAT 1.10: a picture pair renders as two images for overwatch's theme, and both are served; UAT 1.9: a part the parser
// couldn't read is noted with its line and still shown as written.
func TestDocPage(t *testing.T) {
	s, _ := pagesServer(t)
	body := get(t, s, "localhost:8686", "/p/example/ledger/doc/adr-0004").Body.String()
	contains(t, "the ADR page", body,
		`<span class="themed">`, `src="/img/example/main/apps/ledger/docs/diagrams/arch-light.svg"`, `class="theme-dark"`,
		`href="/p/example/ledger/doc/roadmap#design"`, // a link to another doc opens it here
		`<code>apps/ledger/docs/adr/0004-diagram.md</code>`)
	for _, img := range []string{"/img/example/main/apps/ledger/docs/diagrams/arch-light.svg", "/img/example/main/apps/ledger/docs/diagrams/arch-dark.svg"} {
		if w := get(t, s, "localhost:8686", img); w.Code != 200 {
			t.Errorf("%s: %d", img, w.Code)
		}
	}
	// the made-up README reads, so give a doc a status the vocabulary doesn't know
	body = get(t, s, "localhost:8686", "/p/example/ledger/doc/uat").Body.String()
	contains(t, "the UAT page", body, `<div class="prose">`, "<table>")
}

func TestUnreadableNoted(t *testing.T) {
	s, root := pagesServer(t)
	_ = s
	writeTo(t, filepath.Join(root, "apps/certs/README.md"), "# certs\n\nStatus: **paused**\n")
	// a fresh server builds its board from the changed file
	s, _ = pagesServerAt(t, root)
	body := get(t, s, "localhost:8686", "/p/example/certs/doc/readme").Body.String()
	contains(t, "the README page", body, "Couldn't read 1 part of this doc", `line 3: status &#34;paused&#34; isn&#39;t one of`, "Status: <strong>paused</strong>")
}

// pagesServerAt serves a board of an existing fixture repo.
func pagesServerAt(t *testing.T, root string) (*Server, string) {
	t.Helper()
	cfg := &repoconfig.Config{Vocabulary: repoconfig.DefaultVocabulary, Repos: []repoconfig.Repo{{Name: "example", Path: root,
		DefaultBranch: "master", Projects: "apps/*", Docs: repoconfig.DefaultDocs}}}
	live := board.NewLive(cfg, 0, slog.New(slog.DiscardHandler))
	allowed, _ := hosts.Parse(hosts.DefaultAllowed)
	s, err := New(Options{Version: version.Info{Release: "test", Commit: "test"}, Log: slog.New(slog.DiscardHandler), AllowedHosts: allowed,
		Web: testWeb(t), Boards: live, Images: live, Statuses: repoconfig.DefaultVocabulary.Statuses})
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

// UAT 1.15: About shows the release, the repos and the targets by host, never a token; UAT 1.16: overwatch's own 404.
func TestAboutAndNotFound(t *testing.T) {
	s, _ := pagesServer(t)
	body := get(t, s, "localhost:8686", "/about").Body.String()
	contains(t, "About", body, "/home/you/src/example", "board.example.com", "SIL Open Font Licence", "MIT-licensed")
	w := get(t, s, "localhost:8686", "/no/such/page")
	if w.Code != 404 || !strings.Contains(w.Body.String(), "Back to the projects") || !strings.Contains(w.Body.String(), "Overwatch · test") {
		t.Errorf("404: %d", w.Code)
	}
}

func TestRoadmaps(t *testing.T) {
	s := worktreeServer(t)
	page := get(t, s, "localhost:8686", "/roadmaps/example/ledger").Body.String()
	contains(t, "a chosen roadmap", page, `<title>Roadmaps - Overwatch</title>`, `href="/roadmaps/example/ledger" aria-current="true"`, `aria-label="Roadmap of ledger"`)
	if w := get(t, s, "localhost:8686", "/roadmaps/example/nothing"); w.Code != 404 {
		t.Errorf("a project that isn't there: %d", w.Code)
	}
	if w := get(t, s, "localhost:8686", "/roadmaps/example/ledger?v=gone"); w.Code != 200 {
		t.Errorf("a worktree that has gone: %d", w.Code)
	}
}
