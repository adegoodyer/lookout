# Changelog

## [Unreleased]

## [0.9.2] - 2026-12-26

### Changed

- the dark theme has a lighter, softer background, with a slightly darker menu. The light theme is as it was

## [0.9.1] - 2026-12-26

The app is the same as in 0.9.0, which has a container image but no downloads because its release stopped at the tests.

### Fixed

- two tests needed the built CSS and JavaScript, so they failed in the release's fresh checkout. They now use a stand-in, like the other tests
- a test of many quick saves could fail on a slow machine, when a build fell while the test had a file half written

## [0.9.0] - 2026-12-26

### Added
- the home page can show your running Claude Code sessions, those that need you first, then those that finished, then those working. Each has a timeline of when it worked and when it waited for you, over the last 1, 4 or 12 hours, and a row you click opens a card with its last message. Sessions quiet for over 4 hours are folded away, and the projects without a session are listed beside the latest changes. A hook, `hooks/claude-sessions.py`, tells Overwatch about them through the folder in `OVERWATCH_SESSIONS_DIR` ([how to set it up](docs/sessions.md)). Without it the home page is your steps, as before
- a session you have finished with can be dismissed from the home page. It comes back when it next does something. Sessions that finished their turn over 4 hours ago move to **Quiet** by themselves, and so does an empty chat, such as one you ran `/clear` in
- a session in VS Code can be reached from the home page: **Open chat** brings up its window and a second click opens the chat
- the title of the home page starts with how many sessions need you, and **Settings** can turn on a desktop notification for each
- the activity outlives a restart when `OVERWATCH_STATE_DIR` names a folder Overwatch can write to. **Settings** has how long to keep it, 90 days at first, and there are never more than 10,000 changes
- **Activity** has 50 changes to a page
- a mark at the top right says whether the page is getting live updates. Click it for when it connected, when the last update came and how changes are found
- **Roadmaps** in the menu has every project's roadmap to read, with a searchable list of them beside it and a switch to the version in a worktree that changed it
- filters for the changes: by kind wherever they are listed, and by project on Activity
- `overwatch init` looks at your repos and writes a first `overwatch.yaml` for them
- `overwatch check` lists what it read from each project and what it couldn't: a file under another name, a table without the columns it needs, a decision record with no number or status
- a roadmap or acceptance tests can be a list of checkboxes (`- [ ]`) in place of a table
- decision records can keep their status in front matter or under a **Status** heading, have any number of digits in their name and be `rejected` or `deprecated`
- `vocabulary` in `overwatch.yaml` takes your own names for columns, phase headings and the open questions, and `stages` says which of your statuses mean specified, building, live and retired
- `links.label` names the site a repo is hosted on. Without it the name comes from the address, so a link to GitLab no longer says GitHub
- Claude Code's permission prompts can be allowed or denied from the home page, and the questions of its question tool answered there, on cards that open by themselves, for sessions in VS Code. It is off until you [set it up](docs/sessions.md#answering-permission-prompts-and-questions) and needs an access token

### Changed
- the example projects are DevOps ones: a cloud cost tracker, certificates, rollouts, a wallboard, restore drills and an uptime checker
- your steps have a page of their own, **Your steps** (`/steps`), in two groups. **Ready for you** has those with nothing unfinished in the way. **Coming up** has the rest, each with what it waits for, such as "after 2.2 the importer", marked **yours** when that is your step too. It shows the nearest step of each project and folds the rest under it. They replace "Waiting on you now", "Later in the current phase" and "In later phases", which followed the order of the roadmap and ignored its `Needs` column
- **Phases** has a row per phase or step with its state as an icon: finished ones have a green tick and fade, and the current one is lit. Finished phases of a project fold. A project's page shows its roadmap and acceptance tests the same way
- each project on Phases switches between the list and a small map of its own, which this browser remembers. The map of every project together is a link away
- the current phase and step follow the latest dated tick, in place of the first step left, so a step put off in an early phase is no longer called current. This changes the Projects page and the maps too
- **Worktrees** lists them by repo, both in alphabetical order. **Latest first** has the order it had before. A repo's worktrees hang from it on a line, as in a file tree
- a repo with no `worktrees` setting now shows its worktrees, wherever they are, because git says where to look. Set `worktrees: none` to leave them out
- front matter at the top of a doc is no longer shown as a heading
- a new look: white or deep slate with thin lines in place of boxes, and one sans-serif, Schibsted Grotesk. Colour is only for meaning: orange for what waits for you, blue for work under way and green for done. The menu is down the left in named groups, which a button collapses to icons, or along the top of a narrow window, and pages use the whole width
- what changes on the home page moves to its new place, and pages fade from one to the next. Neither happens if your system asks for less motion
- **Projects** says what its two tables hold, now called **With a plan** and **Without a plan**
- a step on Your steps is its name with your part of it below, on one line, in place of the start of its whole text

## [0.8.0] - 2026-12-26

### Added
- an icon, for the browser's tab and for Overwatch installed as an app from the browser

### Changed
- the Map page is called **Phases** and opens on the list, with the map one click away: `/phases` and `/phases/map`, and the same for each project. The old addresses lead to the new ones
- a doc is centred and wider, close to how GitHub shows it
- the link to a doc on GitHub is a button with GitHub's mark, and beside each step, criterion and finding it is the mark alone
- on a wider window the menu is on the right of the header, beside Search

### Fixed
- a table in a doc no longer splits its dates, numbers and short words over several lines. A table with no room for its columns scrolls sideways

## [0.7.0] - 2026-12-25

lookout is now called Overwatch. To move from v0.6: rename `lookout.yaml` to `overwatch.yaml`, change the `LOOKOUT_` at the start of each environment variable to `OVERWATCH_` and use the image `ghcr.io/adegoodyer/overwatch`. Boards already made by board sync carry on, because their ids are unchanged.

### Added
- the map and its list are pages of their own, for each project (`/p/<repo>/<project>/list`) and for all of them (`/list`), with a switch between the two
- the latest changes on the home page, under **Recent changes**

### Changed
- **breaking:** the program, its image, its environment variables, its config file and its metrics (`overwatch_...`) have the new name. Settings kept in the browser (theme, text size and font) and a sign-in with a token start again
- the home page is **Next steps**, which was called Your steps, and has no entry in the menu: click the name. The projects moved from `/` to `/projects`. `/yours` leads to the home page
- the map fills the window, with the key, the zoom and the selected step's details floating over it. On a small screen they are one row along the bottom and open as sheets
- the choice of what the map draws is in its key
- a warmer look: paper and clay colours, with serif titles
- the Projects page no longer repeats the feed or the count of steps waiting for you

### Fixed
- a step such as "release v1 and **you** - try it" is called "release v1" on the map and on its synced card, not "release v1 and you"

## [0.6.0] - 2026-12-25

### Added
- board-sync/v1, the interface for keeping a board in another app in step with a project: `docs/board-sync.md`, its JSON Schema and example requests to test a receiver with
- board sync: with a sync target in `lookout.yaml`, a project's page can export it as a board to an app that receives boards. The board then follows the docs in the main checkout. The page shows the last sync or what went wrong, with Sync now and Unbind
- `LOOKOUT_URL`, the address you open lookout at, for the links on synced cards
- `lookout_sync_runs_total` in `/metrics`

## [0.5.2] - 2026-12-24

### Added
- porch, an example project whose roadmap shows the dependency map with phases that overlap. The README has an animated picture of it
- how to use lookout with Claude Code, in the README

### Fixed
- a dashed arrow on the map could run behind another box, once finished phases were folded or where another project's steps stood between two phases
- long arrows on the map tilted by a pixel or two

## [0.5.1] - 2026-12-24

### Added
- **Show finished** on the map, for every step at once. Without it, a finished phase is one small box and so are the finished steps of a phase still going: click one to see inside
- with nothing selected, the panel beside the map lists what is ready to start and what is blocked, and by what

### Changed
- the map opens on the whole of what is left, in larger text
- arrows between steps in different phases run in the gaps between the boxes instead of behind them, and one between two finished steps shows only when you select either, or with **Show finished**
- finished steps on the map are grey with a tick, so they don't stand out more than the work left
- the steps a phase needs in another project are drawn beside that phase

## [0.5.0] - 2026-12-24

### Added
- the dependency map, on a project's **Map** tab: its phases as boxes and its steps in them, with a solid arrow for each entry in the roadmap's `Needs` column, into other projects too, and a dashed one where the doc only gives an order. A step waiting for something unfinished is marked blocked, and steps that need each other in a circle are marked as a cycle. Select a step to see its text, its criteria, what it needs and what waits on it
- **Map** in the header: every project's phases on one map, joined where a step needs a step in another project
- a map open in a page updates as the docs change and leaves your view and what you have selected alone
- the map moves and zooms with a mouse, a finger or the keyboard, and the same steps are in a list under it
- [a guide to the docs lookout reads](docs/doc-layout.md): each file, what is taken from it and how to write the `Needs` column
- Cytoscape.js and dagre, which draw it, in a script only the map pages load. Their licences are on About

### Changed
- progress is a small pie beside its count, on the overview and on project pages, in place of the bars. A finished one is a faded tick, so what is left stands out

## [0.4.1] - 2026-12-24

### Added
- a strip at the top of the overview: how many steps are waiting on you, how many warnings there are and the latest change, each a link to more
- the overview can show only the projects with warnings

### Changed
- projects with no status, roadmap, acceptance tests or open questions are in a shorter table of their own, "Other projects", beside "Just changed" on a wide screen
- a project's next step takes one line on the overview, and the page uses more of a wide screen
- amber means a warning and nothing else: open questions, worktree changes, drafts and the `specification` status are neutral

### Fixed
- a date in "Last change" ran into the arrow at the end of its row, and "9 warnings" wrapped
- a step whose table has no numbers was shown with one lookout had made up, such as `later.1`

## [0.4.0] - 2026-12-24

### Added
- "Your steps": every open roadmap step marked **you** in bold, in every project, with those a project is waiting on now first. `vocabulary.yours` in `lookout.yaml` changes the word
- each project's next step on the overview, under its phase, which opens it there
- when each project's docs last changed, in any checkout, as a column that sorts
- a check, `status-behind`: every step done but the project isn't `live`, or half of them done but it isn't `building`
- every column of the overview but Phase sorts, in either direction, and its heading shows an arrow: which way the table is sorted now, or that it can be. A project with nothing in that column comes last

### Changed
- the overview's filters are behind a "Filter and sort" button. A filter that is on shows beside the title, where a click removes it
- progress bars are thicker, with an empty part that is easy to see in both themes and the percentage beside them. A finished one is green
- the overview is quieter: a dash where a project has nothing, and one count of its decisions

### Fixed
- the overview was in order of repo, though its heading said it was by name

## [0.3.1] - 2026-12-24

### Added
- a Decisions page for each project, listing every decision record with its title, date and status, and links to the previous and next one on each record

### Changed
- a click anywhere on a project's row opens it, not only on its name
- a project's decision records are one Decisions tab, not a tab each, and are labelled "ADR 0004" rather than "0004". The tabs wrap rather than scroll sideways
- the search button says Search and Ctrl K on wider screens, and a search from a project's page puts that project's results first
- the overview and Worktrees are cards on a tablet as well as a phone, and a card leaves out what a project has nothing for

### Fixed
- words in the overview's narrow columns broke in the middle on a tablet or a small window

## [0.3.0] - 2026-12-24

### Added
- search: Ctrl+K, or `/` outside a text field, finds any step, acceptance criterion, decision, open question or heading by the words in it, in every project and worktree, and Enter opens it where it is. A number finds a step or criterion, and a project's name narrows to it: "ledger 2.1". The same results are a page at `/search`, which needs no JavaScript
- checks: eleven rules that find where a project's docs have drifted, such as a decision record the specification doesn't list, a step naming a criterion that doesn't exist, a number used twice or a link to nothing. Findings are on the project's page with the file and line and counted on the overview. `checks` in `lookout.yaml` turns a rule off or changes its severity
- `runbook` in the config's `docs`, for the check that a live project has one
- a fourth example project, parcel, whose docs have drifted once for each check

### Changed
- a heading's anchor is now the one GitHub gives it, so a link to a heading with an accent, an underscore, punctuation or a link in it works in both

### Fixed
- the green of "live" and "done" was a little too light to read easily on the light theme's page background

## [0.2.2] - 2026-12-24

### Changed
- lookout starts faster: the first read of the repos uses every core rather than one

### Fixed
- a `README.md` or template beside the decision records was listed as decision 0000, with a link that gave a 404. It keeps its tab but is no longer counted

## [0.2.1] - 2026-12-24

### Fixed
- a link to a worktree's version of a project, such as one in the feed, gave a 404 once the worktree's changes were merged or undone or the worktree was removed. It now shows the main checkout's version and says why

## [0.2.0] - 2026-12-23

### Added
- live updates: a doc saved in any checkout shows in every open page within about a second, with no reload. What you had open, where the keyboard was and the scroll stay as they were. A hidden tab closes its connection and catches up when you come back
- a banner on every live page while lookout is stopped; the page reconnects by itself and shows what it missed
- a feed of what changed, on the overview, on each project's page and in full on the Activity page: a step done, a criterion ticked, a decision accepted, a question closed, a commit, a worktree opened or removed. It holds the last 500 changes in memory, so it starts empty each time lookout starts
- the Worktrees page: each linked worktree with its branch, the projects it changes, its last change and commit and whether it is active
- a word-by-word diff of any doc a worktree changed, against where its branch left the default branch
- `LOOKOUT_POLL_INTERVAL`: looks for changes that often where file events don't arrive. lookout also switches to polling by itself, and says so, when the machine's file watches are used up
- metrics for the board and the live stream: `lookout_projects`, `lookout_checkouts`, `lookout_unreadable`, `lookout_parse_duration_seconds`, `lookout_watch_events_total`, `lookout_poll_scans_total` and `lookout_sse_clients`

### Changed
- reading the repos again takes a fraction of the first read: only what changed is parsed and rendered

### Fixed
- with several repos, a link from one doc to another could lead to a 404 when two repos had a file at the same path

## [0.1.1] - 2026-12-23

### Fixed
- a step or criterion marked `⬜` with a `✅` later in the same cell (half done) counted as done; the mark the cell starts with decides now

## [0.1.0] - 2026-12-23

### Added
- `lookout.yaml`, named by `LOOKOUT_CONFIG`: the repos to read with their worktrees, where each project's docs are (the App Factory layout by default), the words the docs use, the checks and the board-sync targets. `lookout serve` won't start without a valid one
- `schema/lookout.schema.json`: the config's JSON Schema, for editors and for `lookout check [file]`, which reports every problem with its line - including what a schema can't catch, such as two repos with one name or a sync target over plain http to another machine
- `LOOKOUT_TOKEN_FILE`: an access token of at least 32 characters. When set, every page asks for it once per browser and keeps a keyed hash of it - never the token - in an `HttpOnly`, `SameSite=Strict` cookie; health checks stay open. A host beyond this machine is allowed only with one
- every form lookout serves carries a per-start token and is accepted only from an allowed host, so another site can't make your browser submit one
- finding what to read: each repo's main checkout and its worktrees (through go-git, with no git binary), the projects in each, drafts that exist only in a worktree and for each worktree the docs it changed since its branch left the default branch
- reading git maintenance's `loose-*.pack` files, which go-git doesn't look for: without them, recent commits in a repo where `git maintenance` runs can't be found
- reading the docs: a README's title, facts and status; a specification's decisions (with the decision records each links to) and open questions, closed when struck through or answered "closed"; acceptance criteria per phase with their ticks, dates and `[A]`; roadmap steps per phase with their criteria (ranges expanded) and an optional `Needs` column; decision records' number, title, status and what they supersede. N/A, ➖, dropped and superseded rows count as set aside, not open; anything that can't be read - a row cut off from its table by a blank line, a status the vocabulary doesn't know - is reported with its line
- rendering a doc: markdown with tables and heading anchors, its links and images resolved against the doc's place in the repo, GitHub's light and dark `<picture>` pairs following lookout's own theme and everything but a short allow-list removed, so script in a doc can't run on the page
- `/img/`: serves only the images a doc shows, read under the never-read rules; an SVG gets a sandboxing Content Security Policy, so a script in it can't run even when its URL is opened
- `lookout check` checks the setup as well as the config: each repo it can read and why not, a repo mounted at a different path inside the container than on your machine, the watches file events need (`--events` waits while you save a doc and suggests polling when none arrives), each sync target's answer - asked without its token - and a token file other users can read. An empty folder where a repo should be is named as a submodule that was never filled in. It exits 1 on a problem; warnings leave it 0
- the look: neutral surfaces, one accent colour, green, amber and red only for status, the footer at the bottom of the window, self-hosted fonts - built with Tailwind and esbuild by `cmd/build` (no Node) into fingerprinted files browsers keep for a year, with the page script held under 50 KB
- Settings: theme (system, light or dark), text size and font (sans, serif or hyperlegible), kept in the browser and applied before the page first paints
- the board: an overview of every project - status, current phase, steps done, criteria ticked, decision records, open questions and anything that couldn't be read - filtered by repo and status and sorted by name, status or progress, as cards on a phone; a page per project with its facts, progress per phase, open questions, decision records and each doc rendered on its own tab; a switcher to each worktree's version, with its changed docs marked and drafts that exist only in a worktree; "open on GitHub" at the line; About and lookout's own 404 and 500 pages. Until the file watcher, a page reload more than 5 seconds after the last build shows a change
- `examples/`: a made-up repo with three projects and a worktree's changes, `make-repo.sh` to turn it into a real git repo with a `lookout.yaml` and a `compose.yaml` to copy; the README's screenshots come from it
- browser tests in CI against the example repo: every page at 360 px with no sideways scroll and 44 px controls, the settings kept and on before first paint, no serious accessibility problem in either theme, every coloured mark with a word and a search of lookout's log for anything it should never hold
- the never-read rules: lookout opens only a project's configured docs, never a path that leaves the checkout, a link that points outside it, anything in `.git` or a file that holds secrets (`.env`, keys, token files, Terraform state), whatever the config says

## [0.0.1] - 2026-12-23

### Added
- `lookout serve`: the server's skeleton - `/healthz`, `/readyz`, `/version` and `/metrics`, a strict Content Security Policy and security headers on every response, logs that record the route and status but nothing else and a clean shutdown on `SIGTERM`
- the host check: lookout answers only the host names in `LOOKOUT_ALLOWED_HOSTS` (this machine by default), which stops DNS rebinding; a host beyond this machine stops the start until the access token arrives
- `lookout check`: checks the settings and says what is wrong
- `lookout healthcheck`: asks the running server's `/healthz`, for Docker's health check in an image with no shell or curl
- `lookout version`: the release and commit
- the container image, built from the `Dockerfile` on distroless, running as a non-root user
- the README, security policy, contributing and development guides, issue forms and Renovate settings
- CI on every push and pull request (lint, tests, the docs check and gitleaks over every commit) and a daily govulncheck
- releases from a `v*` tag: tarballs and Linux packages with attested checksums and a signed multi-arch image on `ghcr.io`
