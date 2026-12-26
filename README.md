# Overwatch

[![Status: work in progress](https://img.shields.io/badge/status-work_in_progress-orange)](#status)
[![CI](https://github.com/adegoodyer/overwatch/actions/workflows/ci.yml/badge.svg)](https://github.com/adegoodyer/overwatch/actions/workflows/ci.yml)
[![Vulnerabilities](https://github.com/adegoodyer/overwatch/actions/workflows/vulnerabilities.yml/badge.svg)](https://github.com/adegoodyer/overwatch/actions/workflows/vulnerabilities.yml)
[![Go version](https://img.shields.io/github/go-mod/go-version/adegoodyer/overwatch)](go.mod)
[![Go Reference](https://pkg.go.dev/badge/github.com/adegoodyer/overwatch.svg)](https://pkg.go.dev/github.com/adegoodyer/overwatch)
[![Licence: MIT](https://img.shields.io/badge/licence-MIT-blue)](LICENSE)

**A live board for projects you build with [Claude Code](https://claude.com/product/claude-code).** Claude Code is Anthropic's coding agent. When it works from a written plan, the plan lives in Markdown files in your repo: a specification, acceptance tests, a roadmap and decision records. Overwatch shows all of them on one page and updates it as Claude edits them.

With several Claude sessions running, each in a git worktree of its own, it's hard to know how far each one has got. Overwatch reads your main checkout and every worktree, so when Claude ticks a step in any of them the board shows it within a second, long before the change is merged. You can see what each session is changing, what comes next and which steps are waiting for you.

It runs as a container on your own machine with your repos mounted read-only. It needs no API key and never contacts Anthropic, and the board works just as well for docs you or another agent write. To show your running sessions too, you add a small [Claude Code hook](docs/sessions.md), a script that Claude Code runs as a session works. If you turn it on, the hook also lets you answer a session's permission prompts and questions from Overwatch.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/map-dark.gif">
  <img alt="The map of an example project as its roadmap is edited: a row is ticked in the file, the step on the map turns to done, the steps that were waiting for it stop being blocked and finished phases fold into one box" src="docs/images/map-light.gif">
</picture>

*An example project's map while steps are ticked in its roadmap. The line at the top is the row being saved.*

- [Status](#status)
- [What It Does](#what-it-does)
- [Using It with Claude Code](#using-it-with-claude-code)
- [How It Works](#how-it-works)
- [Running It](#running-it)
- [Settings](#settings)
- [Checks](#checks)
- [Security](#security)
- [Contributing](#contributing)
- [Licence](#licence)

## Status
**Work in progress - v0.9 is out: the board, live, with your running Claude Code sessions, search, checks, what to do next, a map of what needs what and board sync to another app.** It reads your repos and their worktrees, shows every project, updates open pages as the files change, finds anything in them and points out docs that have drifted. Each release added one of the parts below:

| Release | Adds |
| ------- | ---- |
| v0.1 (out) | the board: your repos, projects and worktrees found from a config file, each project's docs read and rendered, a portfolio overview and a page per project |
| v0.2 (out) | live updates: pages change as files change, a feed of what just happened and a view of what each worktree is changing, with a diff against where its branch left the default branch |
| v0.3 (out) | Ctrl+K search over every doc, step and criterion and checks that point out docs drifting from their layout |
| v0.4 (out) | each project's next step and last change on the overview, sorting by any column, your own steps in one list and a page of decisions |
| v0.5 (out) | a dependency map of phases and steps, across projects too |
| v0.6 (out) | [board sync](docs/board-sync.md): bind a project to a kanban board in another app, so its steps become cards that follow the docs |
| v0.7 (out) | the new name (it was called lookout), your next steps as the home page and a map that fills the window |
| v0.8 (out) | phases as a list first with the map beside it, docs laid out as GitHub shows them and an icon |
| v0.9 (out) | your running [Claude Code sessions](docs/sessions.md) as the home page, with their prompts answered there, `overwatch init`, more ways to lay out docs and a new look |

## What It Does
| Feature | What you get |
| ------- | ------------ |
| sessions | the home page: your running [Claude Code sessions](docs/sessions.md), those that need you first, then the projects nobody is working on. It needs a small hook, and without it the home page is your steps |
| your steps | every open step that waits for you, in every project |
| projects | a row per project with its status, current phase, acceptance criteria ticked, roadmap progress, open questions and decision records |
| project pages | the README, specification, acceptance tests, roadmap and each decision record rendered, with progress per phase |
| worktrees | each open worktree with its branch, the docs it changes and whether it's active and a live diff of any changed doc against where its branch left the default branch |
| activity feed | changes as they happen, written as what changed ("step 1.4 done in feature-search"), not as file events |
| search | Ctrl+K over everything Overwatch has read |
| checks | warnings when a doc doesn't match the layout it's meant to follow, such as a decision record the specification doesn't list |
| phases | phases, steps and criteria as a list or as a dependency map, a graph that fills the window and that you can pan and zoom, from an optional [`Needs` column](docs/doc-layout.md#the-needs-column) in a roadmap |
| board sync | one-way: the docs win and the receiving app makes its board match, through [a documented interface](docs/board-sync.md) that any app can implement |
| no database | the board is built from your repos, so a restart shows the same one. Only the activity and its settings are saved, in a folder you choose |

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/sessions-dark.png">
  <img alt="The home page for the example repo: a timeline with a row for each running session, showing when it was working and when it was waiting for you, then the recent changes and the projects nobody is working on" src="docs/images/sessions-light.png">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/overview-dark.png">
  <img alt="Overwatch's Projects page for the example repo: a strip saying what the checks found and what changed last, then the projects with their status, current phase, steps done, criteria ticked, decision records, open questions and what the checks found; one is a draft that exists only in a worktree" src="docs/images/overview-light.png">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/project-dark.png">
  <img alt="A project page: the version switcher between the main checkout and a worktree, tabs for each doc, the roadmap's phases with each step's status and a link to open it on GitHub, with what changed recently and what the checks found beside them" src="docs/images/project-light.png">
</picture>

## Using It with Claude Code
Overwatch shows what is in the files, so Claude has to keep them up to date as it works. The way to ask for that is your repo's `CLAUDE.md`, the file of instructions Claude Code reads at the start of every session. This is an example to copy and change:

```markdown
## Planning docs
- each project keeps its plan in `docs/`: `01-specification.md`, `02-user-acceptance-tests.md`, `03-roadmap.md` and a decision record per choice in `docs/adr/`
- tick a roadmap step as soon as it's done, with the date: `| ✅ 2027-01-10 | 1.1 | ...`. Do the same for each acceptance criterion it meets
- mark a step only I can do with **you** in bold
- work on each change in a git worktree of its own
```

Then keep Overwatch open while Claude works:
- **Sessions**, the home page, shows which session needs you next, once [its hook](docs/sessions.md) is set up
- **Your steps** collects the roadmap steps waiting for you, across all your projects
- **Projects** shows each project's progress and its next step
- **Worktrees** shows which sessions are active and what each has changed, with a live diff
- **Activity** lists each step and criterion as it's ticked

[How Overwatch Reads Your Docs](docs/doc-layout.md) has the full layout, with an example of each file.

## How It Works
Overwatch is one Go binary in a small container. It reads your repos through read-only mounts, at the same paths as on your machine so that each worktree's link back to its repo still works. It watches the directories that hold your docs, parses each change into a model kept in memory and sends the update to open pages. Where your docs live and how they are laid out comes from a config file, with a default layout (`docs/01-specification.md`, `docs/02-user-acceptance-tests.md`, `docs/03-roadmap.md` and `docs/adr/`) that you can change per repo. [How Overwatch Reads Your Docs](docs/doc-layout.md) explains what it takes from each file.

## Running It
To try it on the example repo in this repository - six made-up projects and a worktree - with Docker and Git:

```bash
git clone https://github.com/adegoodyer/overwatch
cd overwatch

# a real git repo with a worktree, made from examples/repo and an overwatch.yaml for it
examples/make-repo.sh /tmp/overwatch-example

# the example repo mounted read-only at its own path, the config beside it; open http://127.0.0.1:8686
docker run --rm -p 127.0.0.1:8686:8080 --user "$(id -u):$(id -g)" --read-only --cap-drop ALL \
  -v /tmp/overwatch-example:/tmp/overwatch-example:ro -e OVERWATCH_CONFIG=/tmp/overwatch-example/overwatch.yaml \
  ghcr.io/adegoodyer/overwatch:0.9.1

cd -
```

### Your Own Repos
Overwatch needs a config file, `overwatch.yaml`, that names your repos and says where their docs are. `overwatch init` looks at a repo and writes a first one. Put the path of your repo in the first line:

```bash
repo=/home/you/src/shop
docker run --rm -v "$repo:$repo:ro" --user "$(id -u):$(id -g)" ghcr.io/adegoodyer/overwatch:0.9.1 init "$repo" > overwatch.yaml
```

For a repo with a `ROADMAP.md` and a folder of decision records, the file looks like this:

```yaml
repos:
  - name: shop
    path: /home/you/src/shop
    default_branch: main
    projects: .                   # the repo is one project; apps/* would make each folder in apps a project
    docs:
      adrs: docs/decisions/*.md
      roadmap: ROADMAP.md
    links:
      file: https://github.com/you/shop/blob/main/{path}#L{line}
```

Read it through and correct what it got wrong. It goes by the names of files, so it can miss one with an unusual name. [How Overwatch reads your docs](docs/doc-layout.md) covers the rest, including how to tell it about your own column names and statuses.

Then copy [examples/compose.yaml](examples/compose.yaml) beside it, set the paths and start it:

```bash
docker compose up -d
docker compose exec overwatch /overwatch check
```

The second command lists what Overwatch read from each project and what it couldn't, with the reason. The repos are mounted read-only at the same path as on your machine, because each worktree's `.git` file names its repo by that path. A worktree outside the repo's folder needs a mount of its own, and the check names any that is missing.

### From Source
To build it from source instead, with Go 1.27 or later: `go run ./cmd/build` once for the CSS and JavaScript (no Node),
then `OVERWATCH_CONFIG=/tmp/overwatch-example/overwatch.yaml go run ./cmd/overwatch serve` serves the example on
http://127.0.0.1:8080.

## Settings
Environment variables, checked at start-up. A bad value stops the start and names the variable.

| Variable | Default | Meaning |
| -------- | ------- | ------- |
| `OVERWATCH_CONFIG` | - | the path of `overwatch.yaml`, which names the repos to read - required by `overwatch serve`. Its shape is in [schema/overwatch.schema.json](schema/overwatch.schema.json) and `overwatch check` reports every problem with its line |
| `OVERWATCH_LISTEN` | `:8080` | the address to listen on, inside the container |
| `OVERWATCH_ALLOWED_HOSTS` | `127.0.0.1:*,localhost:*,[::1]:*` | the host names Overwatch answers, as `host:port` with `*` for any port. A host beyond this machine needs `OVERWATCH_TOKEN_FILE` |
| `OVERWATCH_POLL_INTERVAL` | `0` | how often to look for changes, such as `2s`, where file events don't reach the container (Docker Desktop on macOS and Windows can lose them). `0` uses file events. `overwatch check --events` tells you whether they arrive |
| `OVERWATCH_TOKEN_FILE` | - | a file holding an access token of at least 32 characters (`openssl rand -hex 32`). When it is set, every page asks for the token once per browser |
| `OVERWATCH_URL` | - | the address you open Overwatch at, such as `http://127.0.0.1:8686`, for the links on cards sent by [board sync](docs/board-sync.md) |
| `OVERWATCH_STATE_DIR` | - | a folder Overwatch can write to, where it saves the activity, how long to keep it and the sessions you dismissed. Without it they are lost when it stops |
| `OVERWATCH_PROMPTS_DIR` | - | the folder through which [permission prompts and questions are answered](docs/sessions.md#answering-permission-prompts-and-questions) from the home page. It needs `OVERWATCH_TOKEN_FILE` and `OVERWATCH_SESSIONS_DIR` |
| `OVERWATCH_SESSIONS_DIR` | - | the folder [the Claude Code hook](docs/sessions.md) writes to. When it is set, the home page is your running sessions |

## Your Steps
A roadmap often mixes work Claude or a colleague does with steps only you can do, such as making a token or trying a release. Mark yours with **you** in bold, in the step or in its tick cell:

```markdown
| ⬜ | 2.1 | **you - the deploy key**: made and added to the repo |
| ⬜ | 2.4 | **release v0.2.0** - **you**: try it for a day |
```

The page **Your steps** lists every one still open, in every project, in two groups:

- **Ready for you** has the steps you can start now, because everything they need is finished. A step that names nothing in its `Needs` column waits for every unfinished step above it, in earlier phases too
- **Coming up** has the steps that still wait for something, and says what: "after 2.2 the importer" for a step of the same project or "after rollouts 1.1 one cluster" for another project's, marked **yours** when that step is yours too. Each project shows its nearest step, and "3 more" under it opens the rest. When it waits only because of the order of the roadmap, the nearest unfinished step above it is the one shown

Each step shows its name, which is its text up to where it goes into detail, and your part below it: what follows the last **you** in bold. Click it for the whole text.

A need written in words, such as "the new router", is shown beside the step but doesn't hold it back, because Overwatch can't tell whether it has happened. `vocabulary.yours` in `overwatch.yaml` changes the word.

## Checks
Overwatch points out where a project's docs have drifted from their layout or from each other. What it finds is on the project's page with the file and line, and counted on the Projects page. Nothing is ever hidden because of a finding.

| Check | Finds | |
| ----- | ----- | - |
| `unreadable` | a table row or line Overwatch couldn't read, or a roadmap or acceptance tests in which it found nothing | warning |
| `docs-for-status` | a doc missing for the project's status: `specification` needs a specification and acceptance tests, `building` a roadmap too and `live` a runbook | warning |
| `status-behind` | a status the roadmap has overtaken: every step done but not yet `live`, or half of them done but not yet `building` | warning |
| `adr-in-decisions` | a decision record the specification's decisions table doesn't link (unless it is superseded, withdrawn, rejected or deprecated), or a link to one that doesn't exist | warning |
| `adr-status` | a decision record with no status or an unknown one, or still `proposed` once the project is past `specification` | warning |
| `duplicate-ids` | a step or criterion number used twice | warning |
| `uat-refs` | a step naming a criterion the acceptance tests don't have | warning |
| `needs-refs` | a step whose `Needs` names a step that doesn't exist | warning |
| `internal-links` | a link to a file or heading that isn't there | warning |
| `design-gate-questions` | a question still open once the project is past `specification` | note |
| `live-uat-ticked` | a phase of a `live` project with fewer than half its criteria ticked | note |
| `step-date` | a ticked step or criterion with no date, except in a list of checkboxes | note |

The statuses in this table are the built-in ones. If yours have other names, [`vocabulary.stages`](docs/doc-layout.md#using-your-own-layout) says which mean the same.

Turn a check off, or change how loud it is, in `overwatch.yaml`:

```yaml
checks:
  disable: [step-date]
  severity:
    design-gate-questions: warning # or info, which shows as a note
```

## Security
- **this machine only**: publish the port on `127.0.0.1`. Overwatch also answers only the host names in `OVERWATCH_ALLOWED_HOSTS`, so a web page you visit can't read it by pointing a name of its own at your machine (DNS rebinding). Allowing a host beyond this machine requires an access token and Overwatch refuses to start without one. Put TLS in front (a reverse proxy) when you do, so the token never crosses the network in the clear
- **read-only**: Overwatch never writes to your repos and the container runs with a read-only filesystem
- **only your docs**: it opens only the files your config's doc patterns name, inside each repo and never files such as `.env` or keys, whatever the config says
- **no outbound connections** unless you configure a board-sync target
- report a vulnerability privately: see [SECURITY.md](SECURITY.md)

## Contributing
Ideas, bug reports and pull requests are welcome - see [CONTRIBUTING.md](CONTRIBUTING.md) and [DEVELOPMENT.md](DEVELOPMENT.md) for building and testing.

## Licence
[MIT](LICENSE)

Overwatch is an independent project. It isn't made or endorsed by Anthropic. Claude is a trademark of Anthropic.
