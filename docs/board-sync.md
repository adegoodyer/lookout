# Board Sync

Overwatch shows the plans in your git repos: each project's roadmap, acceptance tests and decisions, read from Markdown files. Board sync is how it can also keep a board in another app in step with a project, such as a kanban app with lists and cards. When a step is ticked in the roadmap, its card is completed in that app.

This document describes board-sync/v1, the HTTP interface that makes it work. It's for anyone who wants an app to receive boards from Overwatch or from any other program that follows the same rules. By the end you'll be able to write a receiver and test it with the example files in this repo.

To use Overwatch with an app that already receives boards, start with [Sending a Project's Board](#sending-a-projects-board).

- [Sending a Project's Board](#sending-a-projects-board)
- [How It Works](#how-it-works)
- [A Board](#a-board)
  - [Ids](#ids)
  - [Limits](#limits)
- [The Requests](#the-requests)
  - [Sending a Board](#sending-a-board)
  - [Listing Boards](#listing-boards)
  - [Stopping](#stopping)
  - [Refusing a Request](#refusing-a-request)
- [What the Receiver Decides](#what-the-receiver-decides)
- [What the Sender Does](#what-the-sender-does)
- [Testing a Receiver](#testing-a-receiver)
- [Changes to the Interface](#changes-to-the-interface)

## Sending a Project's Board
Overwatch calls the app that receives boards a sync target. It sends nothing until you add one:

1. Make a token in the app and save it in a file outside your repos that only you can read (`chmod 600`). In a container, mount the file read-only
2. Add the target to `overwatch.yaml`. `url` is the base address the app gives for board sync:

   ```yaml
   sync:
     targets:
       - name: boards
         url: https://boards.example.com/api/board-sync
         token_file: /run/secrets/boards-token
   ```

3. Set `OVERWATCH_URL` to the address you open Overwatch at, such as `http://127.0.0.1:8686`, so that cards can link back to it. Without it they link to the docs on GitHub, if `links.file` is set
4. Run `overwatch check`, which says whether the target answers and the token file can be read, then restart Overwatch

Each project's page then has a Board sync panel. **Export** makes the board, and from then on it follows the docs in the main checkout. Changes in a worktree aren't sent until they are merged. Nothing is sent while the main checkout is on another branch or while one of the docs can't be read, because the missing cards would be archived. **Sync now** sends the board at once. **Unbind** stops the updates and leaves the board in the app.

This is what each part of the docs becomes:

| In the docs | On the board |
| ----------- | ------------ |
| each phase of the roadmap | a list |
| each step | a card in its phase's list, done when the step is ticked |
| a phase's acceptance criteria | the checklist of a "Phase 1 - acceptance" card at the end of the phase's list |
| other criteria, such as cross-cutting ones | the checklist of a card in an Acceptance list |
| open questions | cards in a Questions list, archived when closed |
| proposed decision records | cards in a Decisions list, archived when accepted |

The token is read from its file for every request, so you can replace it without a restart. If a sync fails, the panel says why and when Overwatch tries again.

## How It Works
There are two sides. The **sender** is the program that knows what the board should look like, which here is Overwatch. The **receiver** is the app that shows the board.

The sender always sends the whole board as it should be now, not a list of changes. The receiver compares it with what it has and makes its own board match. This has two benefits. A request can be sent again safely, because the second one finds nothing to change. A sync that failed also needs no repair, because the next one brings everything up to date.

It goes one way. The receiver never sends anything back, so changes made in the receiver don't reach the Markdown files.

The receiver remembers which boards it keeps in step. The sender doesn't have to, because it asks for the list when it starts.

## A Board
This is a short but complete board, for a made-up project called ledger. It has one list with two cards:

```json
{
  "version": "board-sync/v1",
  "source": { "name": "overwatch", "url": "http://127.0.0.1:8686/p/home/ledger" },
  "board": { "title": "ledger" },
  "lists": [
    {
      "id": "phase:1",
      "title": "Phase 1 - Import",
      "cards": [
        {
          "id": "step:1.1",
          "title": "the accounts page",
          "description": "Lists each account with its balance.",
          "done": true,
          "done_on": "2027-01-04",
          "links": [{ "name": "Roadmap step 1.1", "url": "http://127.0.0.1:8686/p/home/ledger#step-1.1" }]
        },
        {
          "id": "acceptance:1",
          "title": "Phase 1 - acceptance",
          "done": false,
          "checklist": [{ "id": "uat:1.1", "text": "Every account shows its balance", "done": true }]
        }
      ]
    }
  ]
}
```

The table explains each field. [The JSON Schema](../schema/board-sync-v1.schema.json) has the same rules in a form a program can check.

| Field | Needed | What it is |
| ----- | ------ | ---------- |
| `version` | yes | always `board-sync/v1` |
| `source.name` | yes | the sender's name, for the receiver to show beside what it keeps in step |
| `source.url` | no | the page the board comes from. It may only open on the machine the sender runs on |
| `board.title` | yes | the board's name |
| `lists` | yes | every list the board should have, in order. A list can have no cards |
| `lists[].id`, `title`, `cards` | yes | the list's id, its name and its cards in order |
| `cards[].id`, `title`, `done` | yes | the card's id, its title as plain text and whether the work is finished |
| `cards[].done_on` | no | the day the work was finished, as `YYYY-MM-DD`. Only on a card that is done |
| `cards[].description` | no | Markdown. HTML inside it should be shown as text |
| `cards[].links` | no | links with a `name` and a `url`, which is `http` or `https` |
| `cards[].checklist` | no | the card's one checklist: items with an `id`, a `text` and `done` |

A field that is left out is empty. If a card had a description before and the next request has none, the description is removed.

### Ids
Ids are how the two sides agree on which card is which. An id stays the same when the text beside it changes, so a card that is reworded is still the same card. Never match on a title.

- a list's id is unique among the lists on the board, a card's among all its cards and an item's among all its checklist items
- an id has up to 200 letters, digits, `.`, `_`, `:`, `/` and `-` and starts with a letter or a digit
- a card can move: if its id turns up in another list, it is the same card in a new place

### Limits
A receiver has to accept anything within these limits and can refuse what is over them. They also keep one request from filling its memory.

| What | At most |
| ---- | ------- |
| the request's body | 2 MB |
| lists on a board | 100 |
| cards on a board | 1,000 |
| checklist items on a board | 5,000 |
| links on a card | 20 |
| a board's or list's title, a link's name | 200 characters |
| a card's title, an item's text | 500 characters |
| a description | 10,000 characters |
| a URL | 2,048 characters |

The sender shortens text that is too long before it sends it.

## The Requests
The receiver chooses a base URL, such as `https://boards.example.com/api/board-sync`. The paths below follow it. Every request carries a token that the receiver issued:

```http
Authorization: Bearer <token>
```

There are three requests:

| Request | What it does |
| ------- | ------------ |
| `PUT /boards/{id}` | makes a board match the body |
| `GET /boards` | lists the boards kept in step |
| `DELETE /boards/{id}` | stops keeping a board in step |

A board's id follows the same rules as the others and Overwatch uses `lookout:<repo>/<project>`. The prefix is the name Overwatch had up to v0.6, kept so that boards made before then stay in step. The slash is sent as it is, so `PUT /boards/lookout:home/ledger` is a normal request. A receiver has to take everything after `/boards/` as the id.

### Sending a Board
`PUT` is used in two ways. The `If-Match` header tells them apart:

| Sent | Meaning | When the receiver has no such board |
| ---- | ------- | ----------------------------------- |
| without `If-Match` | an **export**: a person asked for this board | create it and answer 201 |
| with `If-Match: *` | a **sync**: keep a board that was exported before in step | change nothing and answer 412 |

The header is there because a person can delete the board in the receiver. Without it, the next routine sync would create the board again.

When the board exists, both forms update it and answer 200. The receiver makes all the changes or none of them. It handles requests for the same board one at a time.

What the receiver does with each difference:

| Difference | What to do |
| ---------- | ---------- |
| a list or card it hasn't seen | create it, after the one it follows in the request |
| different text, links, checklist or list | change it |
| `done` has changed | complete or reopen the card |
| a list or card that is no longer sent | archive it, so that nothing is lost |
| an archived one that is sent again | bring the same one back |
| a checklist item that is no longer sent | remove it |

The answer says what happened to the cards:

```json
{
  "changed": true,
  "cards": { "created": 0, "updated": 1, "completed": 1, "reopened": 0, "archived": 2 },
  "url": "https://boards.example.com/b/42"
}
```

- `changed` is false when the board already matched. The receiver should then do nothing that people would notice, such as sending a notification
- `cards` counts cards only. One that was reworded and completed counts under both. One that came back from the archive counts as created. A new card that is already done counts only as created
- `url` is optional and is the board's page in the receiver

### Listing Boards
`GET /boards` answers 200 with the boards kept in step. A board that was deleted is left out, even if the receiver could still restore it. `url` is optional here too.

```json
{ "boards": [{ "id": "lookout:home/ledger", "url": "https://boards.example.com/b/42" }] }
```

### Stopping
`DELETE /boards/{id}` ends the connection and nothing else. The board and its cards stay in the receiver as ordinary ones that people can edit. The answer is 204, also when there was no such board.

### Refusing a Request
A refused request changes nothing. The body is a problem document ([RFC 9457](https://www.rfc-editor.org/rfc/rfc9457)) sent as `application/problem+json`. Its `detail` is a sentence for a person, because Overwatch shows it on the project's page:

```json
{ "title": "Unprocessable Content", "status": 422, "detail": "Card step:1.2: the title is over 500 characters" }
```

| Status | When | What the sender does |
| ------ | ---- | -------------------- |
| 401 | the token is missing, wrong or revoked | shows the message |
| 409 | an export for a board that was deleted but could still be restored | shows the message |
| 412 | a sync for a board the receiver doesn't keep | treats the project as not exported and stops |
| 413 | the body is over the limit | shows the message |
| 422 | an unknown `version`, a repeated id or a field that breaks the rules | shows the message |
| 429 | too many requests | waits for the time in `Retry-After` |

## What the Receiver Decides
The sender owns what it sends: the board's title and each list's and card's title, description, links, checklist, completion and place in a list. The rest is up to the receiver:

- **Editing what is synced.** Either stop people from changing it or put it back at the next sync. Stopping them is kinder, because nobody loses an edit
- **Everything it adds itself**, such as labels, due dates and comments. The same goes for any card people add to the board. A sync must leave these alone
- **Order.** The order in the request says where something new goes. After that, a receiver can let people rearrange the board
- **What finished work means.** If completing a card records something, such as an entry in a log, don't record it for cards that arrive already done in the first export. That work was finished before the board existed

## What the Sender Does
A receiver can expect the following from Overwatch:

- it sends a board 5 seconds after the project's last change and again every 10 minutes, so most requests change nothing
- it tries again after a failure, first after 30 seconds and then less and less often, up to every 10 minutes
- it waits up to 10 seconds for an answer and doesn't follow redirects, so that the token only goes to the address you configured
- it sends the token over `https`. It uses `http` only to reach its own machine

## Testing a Receiver
[`examples/board-sync/`](../examples/board-sync/) has a set of requests with the answers a receiver should give. `cases.json` lists them in order, starting from a receiver with no synced boards. The other files are the bodies it refers to.

Send each step to `/boards` for a `GET` and to `/boards/` followed by the file's `id` for the others. Then compare the result with these fields:

| Field of a step | Meaning |
| --------------- | ------- |
| `method`, `body` | the request, with the name of the file to send |
| `if_match` | true: send `If-Match: *` |
| `token` | false: send no token |
| `status` | the status to expect |
| `changed`, `cards` | what the answer to a `PUT` should say |
| `boards` | the ids `GET /boards` should list |
| `archived` | the ids of every card that should now be archived, which your test has to look up in the receiver |

Overwatch's own tests do this with a small receiver that keeps its boards in memory. It's in [`internal/boardsync/contract_test.go`](../internal/boardsync/contract_test.go) and is a useful starting point.

The steps don't cover everything. Test these in the receiver as well: a label or a card added by a person survives a sync, two requests for one board at the same moment don't create anything twice and an export of a deleted board gets a 409.

## Changes to the Interface
New optional fields can be added to v1, so a receiver should ignore a field it doesn't know. Anything that would break a receiver gets a new `version`, which an older receiver refuses with a 422.
