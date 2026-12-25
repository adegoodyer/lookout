# How Overwatch Reads Your Docs

Overwatch is a read-only board of the plans in your git repos: it reads Markdown files and shows how far each project has got. This guide is for anyone writing those files. It covers which files Overwatch looks for in a project and what it reads from each one. By the end you'll be able to write docs that fill in the board, including the `Needs` column that draws the dependency map.

Overwatch never changes your files, and every file is optional. A project missing one of them has less on its page. A part that Overwatch can't read is listed on the project's page with its line, so a mistake doesn't go unnoticed.

- [The Files](#the-files)
- [The README](#the-readme)
- [The Specification](#the-specification)
- [The Acceptance Tests](#the-acceptance-tests)
- [The Roadmap](#the-roadmap)
  - [The Needs Column](#the-needs-column)
- [Decision Records](#decision-records)
- [Trying It](#trying-it)

## The Files
A project is a directory, such as `apps/ledger`. The table shows the files Overwatch looks for in it and what each one is for.

| File | What it is | What Overwatch takes from it |
| ---- | ---------- | -------------------------- |
| `README.md` | the introduction to the project | its status |
| `docs/01-specification.md` | what is being built and why | the decisions and the open questions |
| `docs/02-user-acceptance-tests.md` | how you'll know each part works | the acceptance criteria and which are met |
| `docs/03-roadmap.md` | the order of the work | the phases, their steps and which are done |
| `docs/adr/*.md` | decision records (ADRs, short for architecture decision records): one file for each choice that had a real alternative | the title, status and date of each one |
| `docs/05-runbook.md` | how to run it once it's live | nothing, but a check looks for it when the status is `live` |

These are the defaults. If your files have other names, set them under `docs` for the repo in `overwatch.yaml`, Overwatch's config file. The marks and words used below, such as ✅, ⬜ and **you**, can be changed under `vocabulary` in the same file. [The schema](../schema/overwatch.schema.json) describes every setting.

## The README
Overwatch looks for a table row that starts with `Status`, or a line such as `Status: building`. The status is one of `idea`, `specification`, `building`, `live` or `retired`.

```markdown
| Fact   | Value                |
| ------ | -------------------- |
| Status | `building` - phase 1 |
```

## The Specification
A table with the columns `Topic` and `Decision` is read as the list of decisions. A `Why` column is optional. When a row links to a decision record, Overwatch knows that record is listed, and a check reports the ones that aren't.

Under a heading called **Open Questions**, Overwatch reads a table with a `Question` column, or a plain list. A question counts as closed when its text is struck through (`~~like this~~`) or when the column after it starts with "closed" or "decided".

```markdown
## Decisions
| Topic   | Decision       | Why                              |
| ------- | -------------- | -------------------------------- |
| Imports | bank CSV files | [0002](adr/0002-csv-imports.md)  |

## Open Questions
| #   | Question                 | Answer                  |
| --- | ------------------------ | ----------------------- |
| 1   | ~~Which banks first?~~   | closed: the two we use  |
| 2   | Keep receipts as images? |                         |
```

## The Acceptance Tests
An acceptance criterion is a statement you can check, such as "a bank CSV imports with every row in the right month". Overwatch reads every table with a `#` column and a `Criterion` (or `Case`) column. The heading above the table says which phase the criteria belong to.

```markdown
## 1 - Accounts and Imports

| ✓             | #   | Criterion                                     |
| ------------- | --- | --------------------------------------------- |
| ✅ 2027-01-10 | 1.1 | An account can be added and renamed `[A]`     |
| ⬜            | 1.2 | A bank CSV imports with every row in place    |
```

✅ means the criterion is met and ⬜ means it isn't yet. The date is when it was ticked. `[A]` marks a criterion that an automated test covers. When a cell holds both marks the first one counts, so `⬜ in git ✅ 2027-01-10` is still to do. `N/A`, `dropped` or `superseded` in place of a mark sets the row aside, and it then counts as finished.

Leave no blank line inside a table. Markdown ends the table there, so the rows after it are only text. Overwatch reports those rows rather than counting them.

## The Roadmap
The roadmap breaks the work into phases, and each phase into steps. Overwatch reads every table with a `Step` column. The heading above it names the phase: `Phase 1 - Accounts`, or `1 - Accounts` for short.

```markdown
## Phase 1 - Accounts and Imports
Done when last month's statement imports without a fix by hand.

| ✓             | #   | Step                                       | UAT       | Needs         |
| ------------- | --- | ------------------------------------------ | --------- | ------------- |
| ✅ 2027-01-10 | 1.1 | **accounts**                               | 1.1       |               |
| ⬜            | 1.2 | **CSV import** for the first bank          | 1.2 - 1.3 | 1.1           |
| ⬜            | 1.3 | **a second bank** - **you**: export a file | 1.2       | home/files#2.1 |
```

Only `Step` is required. The other columns each add something:

| Column | What it holds | What Overwatch does with it |
| ------ | ------------- | ------------------------- |
| `✓` | the same marks as the acceptance tests | counts progress and finds the next step |
| `#` | the step's number, such as `1.2` | shows it and lets other steps refer to it |
| `UAT` | the numbers of the acceptance criteria the step should meet, with commas between them or as a range such as `1.5 - 1.9` | joins the criteria to the step on the map |
| `Needs` | the steps that must be done first | draws the arrows on the map and marks the step blocked |

A step with **you** in bold is one that only a person can do, such as creating an account. The home page, **Next steps**, collects these from every project.

### The Needs Column
Steps are usually done from top to bottom, and Overwatch draws that order as dashed arrows without being told. Add a `Needs` column when the order alone doesn't say enough: when a step can't start until a certain earlier one is done, when two steps could be done at the same time, or when a step waits for another project.

Each cell holds one or more entries with commas between them:

| Entry | Meaning |
| ----- | ------- |
| `1.1` | step 1.1 of the same roadmap |
| `home/files#2.1` | step 2.1 of the project `files` in the repo `home`. The two names are the ones in the address of the project's page, `/p/home/files` |
| anything else, such as `the new router` | a note, shown when you select the step. Overwatch can't tell whether it has happened, so it doesn't block the step |
| empty or `-` | nothing: the step follows the one above it |

On the map, each step you name gets a solid arrow to the step that needs it. While any of them is unfinished, the waiting step is marked **blocked**. A step that says what it needs has no dashed arrow into it, because it has already said what it follows. To keep the unfinished work in view, the map folds finished phases into one box each and leaves out arrows between finished steps. **Show finished** brings them all back.

Two mistakes are worth knowing about. An entry for a step that doesn't exist is reported by the `needs-refs` check. Steps that need each other in a circle, such as 1.2 needing 1.3 while 1.3 needs 1.2, can never start, so the map marks them all as a cycle.

Only write down real dependencies. A `Needs` entry that repeats the order of the table adds nothing, and somebody has to keep it correct.

## Decision Records
A decision record's file name starts with a four-digit number, such as `0002-csv-imports.md`. Overwatch reads its title from the first heading and its state from a `Status` line in a list. The status is `proposed`, `accepted`, `superseded` or `withdrawn`, and a date after it is shown too. A `Supersedes` line names the records this one replaces.

```markdown
# 0002 - Imports from bank CSV files

- Status: accepted (2027-01-05)
- Supersedes: 0001
```

## Trying It
The [example projects](../examples/repo/apps) follow this layout, and [ledger's roadmap](../examples/repo/apps/ledger/docs/03-roadmap.md) has a `Needs` column with an entry in another project. The README explains how to [run Overwatch on them](../README.md#running-it).
