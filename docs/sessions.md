# Showing Your Claude Code Sessions
This page is for anyone who runs several [Claude Code](https://code.claude.com/docs) sessions at once and wants Overwatch's home page to show which one needs them next. By the end the home page will list every running session by name, with the project it is working on and how long it has been waiting.

## How It Works
Claude Code can run a command of yours when something happens in a session, such as a message being sent or a tool being used. It calls such a command a **hook**. The hook here, [`hooks/claude-sessions.py`](../hooks/claude-sessions.py), is a Python script with no dependencies. It writes one small file for each session to a folder, and Overwatch reads that folder every second.

Overwatch doesn't read Claude Code's own folder, `~/.claude`, because that holds keys and whole conversations. The hook copies out only these details:

| Detail | Example |
| ------ | ------- |
| the session's name | `Fix the CSV import` |
| its state and since when | busy, idle or waiting for a permission or an answer |
| the file or folder it worked on last, which tells Overwatch the project | `/home/you/src/shop/.worktrees/feature-search/apps/ledger` |
| one line of its last message, while it isn't busy | `Shall I merge it?` |
| how many background tasks are still running | `2` |
| where to find it | `VS Code: shop` for a VS Code window with the folder `shop` open, with a link to that window, or its tmux window |
| whether it has touched a folder you leave out | yes or no |

That line is the last question in the message or, when it asks nothing, the message's first line. The files can be read only by you. They stay on your machine, but the line appears on the home page, so anyone who can open Overwatch can read it.

## Setting It Up
1. From a clone of this repo, copy the hook to where Claude Code keeps such scripts and make the folder it writes to:

   ```bash
   mkdir -p ~/.claude/hooks ~/.local/state/overwatch/sessions
   cp hooks/claude-sessions.py ~/.claude/hooks/overwatch-sessions.py
   chmod +x ~/.claude/hooks/overwatch-sessions.py
   ```

2. Add the hook to `~/.claude/settings.json`, Claude Code's settings file. If the file has a `hooks` section already, add these entries to it:

   ```json
   {
     "hooks": {
       "PreToolUse": [{"matcher": "AskUserQuestion|ExitPlanMode", "hooks": [{"type": "command", "command": "~/.claude/hooks/overwatch-sessions.py", "timeout": 10}]}],
       "PostToolUse": [{"hooks": [{"type": "command", "command": "~/.claude/hooks/overwatch-sessions.py", "timeout": 10}]}],
       "PostToolUseFailure": [{"hooks": [{"type": "command", "command": "~/.claude/hooks/overwatch-sessions.py", "timeout": 10}]}],
       "UserPromptSubmit": [{"hooks": [{"type": "command", "command": "~/.claude/hooks/overwatch-sessions.py", "timeout": 10}]}],
       "Notification": [{"matcher": "permission_prompt|elicitation_dialog|elicitation_url_dialog", "hooks": [{"type": "command", "command": "~/.claude/hooks/overwatch-sessions.py", "timeout": 10}]}],
       "Stop": [{"hooks": [{"type": "command", "command": "~/.claude/hooks/overwatch-sessions.py", "timeout": 10}]}],
       "StopFailure": [{"hooks": [{"type": "command", "command": "~/.claude/hooks/overwatch-sessions.py", "timeout": 10}]}],
       "SessionStart": [{"hooks": [{"type": "command", "command": "~/.claude/hooks/overwatch-sessions.py", "timeout": 10}]}],
       "SessionEnd": [{"hooks": [{"type": "command", "command": "~/.claude/hooks/overwatch-sessions.py", "timeout": 10}]}]
     }
   }
   ```

   Sessions that are already running usually pick this up by themselves. Restart one that doesn't.

3. Give Overwatch the folder. In a `compose.yaml` that runs its container, mount the folder read-only and name it in `OVERWATCH_SESSIONS_DIR`:

   ```yaml
   volumes:
     - ${HOME}/.local/state/overwatch/sessions:/run/sessions:ro
   environment:
     OVERWATCH_SESSIONS_DIR: /run/sessions
   ```

4. Start the container again with `docker compose up -d` and send a message in any session. The home page is now called **Sessions** and has a row for that session.

## Reading the Page
At the top is the **timeline**: a row for each session, with a bar that shows when it was working and when it was waiting for you over the last 4 hours. A thin line is time after it had finished. The buttons at the top right change that to 1 or 12 hours. The bars move along by themselves, and a row glides to its new place when its session changes.

When a session asks for a permission or an answer, a card for it opens over the right of the page, with what it asks and the buttons to answer. With several, the cards stack with the oldest at the top. A card goes once you have answered it. The cross in its corner puts it aside without answering, and it stays away until you click the session's row or it asks something new.

Click a row to open a card for any session, with its last message and **Open chat**. Click the row again, or press Escape, to close it. The rows are in this order:

1. **Those that need you.** They can't go on without you. First are the ones that stopped halfway, because they wait for a permission or an answer or met an error, then those whose last message asks you something. These are marked in orange.
2. **Those to read.** They finished their turn and asked nothing.
3. **Those working.** This includes any whose turn ended while a background task was still running.

Within each kind the longest wait is first. The quiet sessions, described below, are folded under the timeline. **Not being worked on** has every project with steps left and no current session, with the step it is at.

A session whose turn ended while commands or agents still run in the background is listed with those working, with how many there are, and can't be dismissed. Claude Code starts a new turn when they finish.

**Idle, may have agents** means the session has done nothing since you added the hook. Overwatch can count the shell commands it left running, but not agents, so look at the session before you dismiss it. The mark goes when the session next does something.

**Quiet sessions** are those that finished their turn over 4 hours ago, and the empty ones: a new chat, or one you ran `/clear` in.

**Open chat** brings up the VS Code window of the session shown. Click it again within two minutes to open the chat itself. It takes two clicks because VS Code opens a chat in the window you used last, and in the wrong window that would start a second copy of it. VS Code may ask once whether to open the link.

**The browser tab's title** starts with how many sessions need you, such as "(2) Sessions". **Settings** can also turn on a desktop notification for each one. Both work while the Sessions page is open in a tab in the background, but not when it is closed.

A waiting session with nothing to answer on the page says where to answer it. That is so for plans, for sessions in a terminal and for any session that has touched a folder in `OVERWATCH_SESSIONS_SKIP`, because what it asks is kept out of Overwatch.

**Dismiss** takes a session off the page until it next does something. It changes nothing in Claude Code. Use it for a session whose tab you closed, because Claude Code can keep such a session running and nothing tells the hook that the tab has gone.

A session is matched to a project by the last file it edited, or the folder its last shell command ran in. One that has done neither since the hook was added shows "no project yet".

## Answering Permission Prompts and Questions
Claude Code asks before it runs a command or changes a file that its settings don't already allow. Overwatch can show those prompts from sessions in VS Code and send your answer back. This is off until you set it up.

Each prompt shows everything the tool was given, with **Allow once** and **Deny**. The prompt stays open in VS Code as well, and whichever is answered first counts. Plans and prompts from sessions in a terminal are answered in Claude Code as before. So are those of a session that has touched a folder in `OVERWATCH_SESSIONS_SKIP`.

Claude can also ask you something with its question tool, which offers options to pick from. Those questions show with a button for each option, a box for an answer of your own and three ready-made replies: "Go with your recommendation", "Not now" and "Explain more before I decide". A question that Claude only writes in its message can't be answered here, because Claude Code doesn't let a hook speak for you. To get more of the first kind, add a line such as this to your `CLAUDE.md`, the file with your standing instructions for Claude:

```markdown
- When you need a decision from me, ask with the AskUserQuestion tool and not with a question at the end of a message
```

**Before you turn it on:** whoever can open the page can let a command run as you, so Overwatch refuses to start with this on unless it has an access token. The token keeps out other people and other websites. It doesn't keep out programs that already run as you, which can write to the answers folder themselves. That includes Claude Code when it is allowed to run commands without asking.

1. Make the folders the prompts and answers go through:

   ```bash
   mkdir -p -m 700 ~/.local/state/overwatch/prompts/asked ~/.local/state/overwatch/prompts/answers
   ```

2. Add this entry to the `hooks` section you made above. The timeout is how many seconds a prompt can wait for Overwatch, here 12 hours. After that it can only be answered in VS Code.

   ```json
   "PermissionRequest": [{"hooks": [{"type": "command", "command": "~/.claude/hooks/overwatch-sessions.py", "timeout": 43200}]}]
   ```

   To try it on one session first, put the entry in `.claude/settings.local.json` of a single folder and start a session there.

3. Give Overwatch the folders and a token. `OVERWATCH_TOKEN_FILE` is in the README's table of settings:

   ```yaml
   volumes:
     - ${HOME}/.local/state/overwatch/prompts/asked:/run/prompts/asked:ro
     - ${HOME}/.local/state/overwatch/prompts/answers:/run/prompts/answers
   environment:
     OVERWATCH_PROMPTS_DIR: /run/prompts
   ```

A prompt is a file only you can read, and it is deleted once answered. Overwatch's log says that a prompt was allowed or denied, but never what it was.

## Leaving Folders Out
Set `OVERWATCH_SESSIONS_SKIP` in front of the command to leave out sessions started in certain folders, with `:` between them:

```json
"command": "OVERWATCH_SESSIONS_SKIP=~/work:~/clients ~/.claude/hooks/overwatch-sessions.py"
```

A session started elsewhere that reads or changes something in one of those folders stays on the page, because it may still need you, but its messages are no longer shown. This looks at the files and commands a session names, so it can miss a command that reaches the folder in a roundabout way.

## When a Session Is Missing or Wrong
- **No sessions at all:** look in `~/.local/state/overwatch/sessions`. If it is empty, the hook isn't running: type `/hooks` in a session to see whether Claude Code has loaded it. If it has files, check the mount and `OVERWATCH_SESSIONS_DIR`.
- **A session you closed is still there:** Claude Code can keep it running without a tab. Press **Dismiss** beside it. One that has really ended goes when any other session next does something, or when the machine restarts.
- **A timeline has only one bar:** the hook records it from the first time it runs in a session, so there is nothing before that. If it never gets a second bar, the copy of the hook you installed is an older one, so copy it again.
- **A session says "working" after you interrupted it:** Claude Code doesn't run a hook when you press Esc, so it is corrected by your next message.
