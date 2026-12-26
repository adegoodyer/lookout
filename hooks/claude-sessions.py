#!/usr/bin/env python3
"""Claude Code hook: tell Overwatch what each running session is doing.

Writes one small JSON file per session to ~/.local/state/overwatch/sessions (or
OVERWATCH_SESSIONS_DIR), which Overwatch reads for its home page: the session's
name, whether it is busy, idle or waiting for you, since when, the file or
folder it worked on last, the window it is in, one line of its last message and
when it worked and waited over the last 13 hours.
Nothing else leaves Claude Code's own files, and nothing is sent anywhere.

Sessions started in the folders of OVERWATCH_SESSIONS_SKIP (separated by ":")
are never written. One started elsewhere that touches a file there stays listed,
but without a line of its messages from then on. Setting it up: docs/sessions.md.

Added to the PermissionRequest event as well, it also puts VS Code's permission
prompts and Claude's questions on Overwatch's home page and waits for the answer given there. The
prompt in VS Code stays open and the first answer counts. This is the only time
it prints anything. It always exits 0.
"""
import glob
import hashlib
import json
import os
import re
import secrets
import signal
import sys
import tempfile
import time
from datetime import datetime, timezone
from urllib.parse import quote

HOME = os.path.expanduser("~")
CLAUDE = os.environ.get("CLAUDE_CONFIG_DIR") or os.path.join(HOME, ".claude")
OUT = os.path.expanduser(os.environ.get("OVERWATCH_SESSIONS_DIR") or "~/.local/state/overwatch/sessions")
PROMPTS = os.path.expanduser(os.environ.get("OVERWATCH_PROMPTS_DIR") or "~/.local/state/overwatch/prompts")
LONGEST = 100_000  # characters of a prompt; Overwatch can't allow a longer one
SKIP = [os.path.realpath(os.path.expanduser(p)) for p in os.environ.get("OVERWATCH_SESSIONS_SKIP", "").split(":") if p]
EDITS = {"Edit", "Write", "NotebookEdit"}
ASKS = {"AskUserQuestion": "an answer", "ExitPlanMode": "a decision on its plan"}
NOTICES = {"permission_prompt": "permission", "elicitation_dialog": "an answer", "elicitation_url_dialog": "an answer"}
STATES = {"busy", "idle", "waiting"}
TRAIL_HOURS, TRAIL_MOST = 13, 300  # a little more than the longest timeline Overwatch draws
SAFE_ID = re.compile(r"^[\w-]{1,100}$")


def load(path):
    try:
        with open(path, encoding="utf-8") as f:
            d = json.load(f)
        return d if isinstance(d, dict) else None
    except (OSError, ValueError):
        return None


def under(path, folder):
    return path == folder or path.startswith(folder.rstrip("/") + "/")


def skipped(path):
    return bool(path) and any(under(os.path.realpath(path), s) for s in SKIP)


def names_skipped(command):
    """Whether a shell command names a skipped folder, as a path or from ~."""
    for s in SKIP:
        for form in {s, s.replace(HOME, "~", 1), s.replace(HOME, "$HOME", 1)}:
            if re.search(re.escape(form) + r"(?![\w.-])", command):
                return True
    return False


def touches_skipped(event):
    given = event.get("tool_input") or {}
    return skipped(event.get("cwd")) or names_skipped(str(given.get("command") or "")) or any(
        skipped(str(given[k])) for k in ("file_path", "notebook_path", "path") if given.get(k))


def alive(pid):
    try:
        os.kill(int(pid), 0)
        return True
    except PermissionError:
        return True
    except (OSError, TypeError, ValueError):
        return False


def running():
    """Claude Code's own list of interactive sessions, by id; None without one."""
    folder = os.path.join(CLAUDE, "sessions")
    try:
        names = [n for n in os.listdir(folder) if n.endswith(".json")]
    except OSError:
        return None
    out = {}
    for n in names:
        d = load(os.path.join(folder, n))
        if d and d.get("kind") == "interactive" and SAFE_ID.match(str(d.get("sessionId", ""))) and alive(d.get("pid")):
            out[d["sessionId"]] = {**d, "file": os.path.join(folder, n)}
    return out


def boot():
    try:
        with open("/proc/sys/kernel/random/boot_id", encoding="ascii") as f:
            return f.read().strip()
    except OSError:
        return ""


def stamp(ms=None):
    at = time.time() if ms is None else ms / 1000
    return datetime.fromtimestamp(at, timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")


def gist(message):
    """One line of a message, and whether it is a question: its last question, or else how it starts."""
    text = re.sub(r"```.*?(```|$)", "", message or "", flags=re.S)
    text = re.sub(r"!?\[([^\]]*)\]\([^)\s]*\)", r"\1", text)  # a link is its words
    lines = [re.sub(r"^[#>\-*\s]+|[*`]", "", ln).strip() for ln in text.splitlines()]
    lines = [ln for ln in lines if ln and not ln.startswith("|")]
    asks = [ln for ln in lines if ln.endswith("?")]
    line = asks[-1] if asks else (lines[0] if lines else "")
    if asks:  # the question itself, not the paragraph before it
        line = re.split(r"(?<=[.!])\s+", line)[-1]
    return (line[:279].rstrip() + "…" if len(line) > 280 else line), bool(asks)


def worked_on(event):
    """The path a tool call was about, or None. A shell command counts by the folder it starts in."""
    given = event.get("tool_input") or {}
    tool = event.get("tool_name")
    path = None
    if tool in EDITS:
        path = given.get("file_path") or given.get("notebook_path")
    elif tool == "Bash":
        path = event.get("cwd")
        m = re.match(r"\s*\(?\s*cd\s+([^\s;&|)\"']+)", given.get("command") or "")
        if m:
            path = os.path.join(path or HOME, os.path.expanduser(m.group(1)))
    if not path or not os.path.isabs(path):
        return None
    path = os.path.normpath(path)
    if under(path, tempfile.gettempdir()) or under(path, CLAUDE):
        return None
    if tool == "Bash" and not in_repo(path):
        return None  # a parent of many projects says nothing
    return path


def in_repo(path):
    while path != os.path.dirname(path):
        if os.path.exists(os.path.join(path, ".git")):
            return True
        path = os.path.dirname(path)
    return False


def trail(old, rec):
    """When the session went from working to waiting to finished, for Overwatch's timeline: [what, since when] pairs."""
    asks = rec["state"] == "waiting" or rec["state"] == "idle" and rec.get("asks") and not rec.get("running")
    now = "waiting" if asks else "busy" if rec["state"] == "busy" or rec.get("running") else "idle"
    out = [t for t in (old or {}).get("trail") or [] if isinstance(t, list) and len(t) == 2]
    if out and out[-1][0] == now:
        return out
    at = rec["since"] if not out or rec["since"] > out[-1][1] else stamp()
    if out and out[-1][1] >= at:
        out.pop()  # it lasted less than a second
    if not out or out[-1][0] != now:
        out.append([now, at])
    oldest = stamp((time.time() - TRAIL_HOURS * 3600) * 1000)
    while len(out) > TRAIL_MOST or len(out) > 1 and out[1][1] < oldest:
        out.pop(0)
    return out


def save(rec):
    path = os.path.join(OUT, rec["id"] + ".json")
    old = load(path)
    rec = {**rec, "trail": trail(old, rec)}
    if old == rec:
        return
    fd, tmp = tempfile.mkstemp(dir=OUT, prefix=".")
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        json.dump(rec, f, ensure_ascii=False)
    os.replace(tmp, path)


def drop(sid):
    try:
        os.remove(os.path.join(OUT, sid + ".json"))
    except OSError:
        pass


def shells(pid):
    """How many shell commands a session has running. Between turns those are the ones it left in the background."""
    children, n = [], 0
    for path in glob.glob(f"/proc/{pid}/task/*/children"):  # each thread has its own
        try:
            with open(path, encoding="ascii") as f:
                children += f.read().split()
        except OSError:
            pass
    for child in children:
        try:
            with open(f"/proc/{child}/cmdline", "rb") as f:
                n += b"/shell-snapshots/" in f.read()
        except OSError:
            pass
    return n


def fresh(sid, native, this_boot):
    """A record made from Claude Code's list alone, for a session no hook has run in yet."""
    state = native.get("status")
    since = native.get("statusUpdatedAt") or native.get("startedAt")
    return {"id": sid, "name": native.get("name") or "", "state": state if state in STATES else "idle", "for": "",
            "since": stamp(since), "path": native.get("cwd") or "", "window": window(native), "link": link(native), "last": "", "asks": False,
            "running": shells(native.get("pid")), "boot": this_boot, "seeded": True, "muted": False, "empty": False}


def window(native):
    """Where to find it: the folder a VS Code window has open, or its tmux target."""
    if native.get("entrypoint") == "claude-vscode":
        return "VS Code: " + (os.path.basename(native.get("cwd") or "") or "/")
    return "tmux: " + native["tmux"].split(".")[0] if native.get("tmux", "").strip(":.") else ""


def link(native):
    """The link that brings up the VS Code window of a session."""
    folder = native.get("cwd") or ""
    if native.get("entrypoint") != "claude-vscode" or not os.path.isabs(folder):
        return ""
    wsl = os.environ.get("WSL_DISTRO_NAME")
    return "vscode://" + (f"vscode-remote/wsl+{quote(wsl, safe='')}" if wsl else "file") + quote(folder.rstrip("/")) + "/"


def apply(rec, event):
    """Change the record by what happened."""
    name, sub = event.get("hook_event_name"), bool(event.get("agent_id"))
    was = rec["state"]
    if name == "SessionStart":
        if event.get("source") == "compact":
            return  # the same conversation, often in the middle of a turn
        rec.update(state="idle", last="", asks=False, running=0, since=stamp())
    elif name == "UserPromptSubmit":
        rec.update(state="busy", last="", asks=False, running=0)
    elif name == "PreToolUse" and event.get("tool_name") in ASKS:
        rec.update(state="waiting")
        rec["for"] = ASKS[event["tool_name"]]
    elif name == "PermissionRequest":
        return  # Claude Code may still decide by itself: see permission
    elif name == "Notification" and event.get("notification_type") in NOTICES:
        if not (was == "waiting" and rec["for"]):
            rec["for"] = NOTICES[event["notification_type"]]
        rec.update(state="waiting")
    elif name in ("PostToolUse", "PostToolUseFailure"):
        # a background agent goes on working after the session's own turn has ended
        if not sub or was == "waiting":
            rec.update(state="busy", last="", asks=False, running=0)
        elif was == "idle":
            rec["running"] = max(rec.get("running", 0), 1)  # the agent itself, which Claude Code's list doesn't mention
        path = worked_on(event)
        if path and not skipped(path):
            rec["path"] = path
    elif name in ("Stop", "StopFailure"):
        last, asks = gist(event.get("last_assistant_message"))
        tasks = event.get("background_tasks")
        rec.update(state="idle", last=last, asks=asks, running=len(tasks) if isinstance(tasks, list) else 0)
        if name == "StopFailure":
            rec.update(state="waiting", asks=False)
            rec["for"] = "you to try again after an error"
    if rec["state"] != "waiting":
        rec["for"] = ""
    if rec["state"] != was or name in ("Stop", "StopFailure"):  # a turn that used no tools is a new one too
        rec["since"] = stamp()
    if name == "SessionStart":
        rec["empty"] = event.get("source") in ("startup", "clear")  # a chat with nothing in it yet
    elif rec["state"] != "idle" or name == "Stop":
        rec["empty"] = False
    rec["seeded"] = False


def visible(text):
    """The text with every character that could hide or reorder what is there spelt out."""
    return "".join(c if c in "\n\t" or c.isprintable() else c.encode("unicode_escape").decode() for c in text)


def fields(given):
    """All of what a tool was given, by name, for a person to read."""
    return [{"name": visible(str(k)), "value": visible(v if isinstance(v, str) else json.dumps(v, ensure_ascii=False, indent=2))}
            for k, v in given.items()]


def call(event):
    """One tool call, as a short key: the prompt for it and its end carry no id in common."""
    text = json.dumps([event.get("tool_name"), event.get("tool_input")], sort_keys=True)
    return hashlib.sha256(text.encode()).hexdigest()


def settle(sid, event):
    """Take away the prompts that what just happened shows to be over; the hooks waiting on them then end."""
    name = event.get("hook_event_name")
    folder = os.path.join(PROMPTS, "asked")
    if name not in ("PostToolUse", "PostToolUseFailure", "Stop", "StopFailure", "UserPromptSubmit") or not os.path.isdir(folder):
        return
    for n in os.listdir(folder):
        path = os.path.join(folder, n)
        p = load(path) if n.endswith(".json") else None
        if not p or p.get("session") != sid:
            continue
        # a turn that ended leaves none open, but an agent in the background may still be asking
        if p.get("call") == call(event) if name.startswith("PostToolUse") else not p.get("agent"):
            try:
                os.remove(path)
            except OSError:
                pass


def waits(native, sid):
    """Whether Claude Code says the session waits for its user; None when the session has ended."""
    d = load(native["file"]) or load(native["file"])  # twice, in case it was being written
    if not d or d.get("sessionId") != sid or not alive(d.get("pid")):
        return None
    return d.get("status") == "waiting"


def sweep(folder):
    """Remove what hooks that were killed left behind."""
    for n in os.listdir(folder):
        path = os.path.join(folder, n)
        try:
            if time.time() - os.path.getmtime(path) > 60:
                os.remove(path)
        except OSError:
            pass


class Over(Exception):
    """Claude Code ended the hook: the prompt was answered there."""


def over(*_):
    raise Over


def questions(event):
    """The questions of Claude's question tool, for Overwatch to show; empty for any other tool."""
    if event.get("tool_name") != "AskUserQuestion":
        return []
    return [{"question": visible(q["question"]), "header": visible(q.get("header") or ""), "multi": bool(q.get("multiSelect")),
             "options": [{k: visible(o.get(k) or "") for k in ("label", "description", "preview")} for o in q.get("options") or []]}
            for q in event["tool_input"]["questions"]]


def allowed(given):
    """What Claude Code is told about a permission."""
    if given.get("allow") is True:
        return {"behavior": "allow"}
    if given.get("allow") is False:
        return {"behavior": "deny", "message": "The user denied this from Overwatch."}
    return None


def answered(asked, given):
    """What Claude Code is told about its questions: the labels picked for each, or the words written instead."""
    try:
        answers = {}
        for q, picks, text in zip(asked["questions"], given["picks"], given["texts"], strict=True):
            said = [q["options"][i]["label"] for i in picks or [] if i >= 0] + ([text] if text else [])
            if not said:
                return None
            answers[q["question"]] = ", ".join(said)
    except (KeyError, IndexError, TypeError, ValueError):
        return None
    return {"behavior": "allow", "updatedInput": {**asked, "answers": answers}}


def ask(sid, event, native, shown_now):
    """Show the prompt in Overwatch and wait for the decision; None means it was decided elsewhere."""
    asked, answers = os.path.join(PROMPTS, "asked"), os.path.join(PROMPTS, "answers")
    for folder in (asked, answers):
        os.makedirs(folder, mode=0o700, exist_ok=True)
        sweep(folder)
    pid = secrets.token_hex(16)
    shown = fields(event.get("tool_input") or {})
    asks = questions(event)
    if asks:
        shown = []
    long = sum(len(f["value"]) for f in shown) > LONGEST
    prompt = {"id": pid, "session": sid, "tool": visible(str(event.get("tool_name"))), "fields": [] if long else shown,
              "too_long": long, "questions": asks, "agent": bool(event.get("agent_id")), "call": call(event)}
    mine, answer = os.path.join(asked, pid + ".json"), os.path.join(answers, pid + ".json")
    for s in (signal.SIGTERM, signal.SIGINT, signal.SIGHUP):
        signal.signal(s, over)
    try:
        while (now := waits(native, sid)) is False:  # in auto mode Claude Code first tries to decide by itself
            time.sleep(0.25)
        if now is None:
            return None
        prompt["since"] = stamp()
        shown_now()
        fd, tmp = tempfile.mkstemp(dir=asked, prefix=".")
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            json.dump(prompt, f, ensure_ascii=False)
        os.replace(tmp, mine)
        moved_on = 0
        while moved_on < 3:  # a moment longer than one status takes to replace another
            given = load(answer)
            if given and given.get("id") == pid:
                made = answered(event["tool_input"], given) if asks else allowed(given)
                if made:
                    return made
                os.remove(answer)  # not one Overwatch would write
            os.utime(mine)  # fails when settle took it away
            moved_on = 0 if waits(native, sid) else moved_on + 1
            time.sleep(0.25)
    except (Over, FileNotFoundError):
        pass
    finally:
        for path in (mine, answer):
            try:
                os.remove(path)
            except OSError:
                pass
    return None


def permission(sid, event, native, rec):
    """Pass a permission prompt or a question to Overwatch and its answer to Claude Code."""
    if native.get("entrypoint") != "claude-vscode" or event.get("tool_name") == "ExitPlanMode":
        return  # elsewhere the prompt may not show while a hook runs, and a plan is better read in Claude Code
    if rec["muted"] or names_skipped(json.dumps(event.get("tool_input"), ensure_ascii=False)):
        return
    path = os.path.join(OUT, sid + ".json")

    def shown_now():
        now = load(path) or rec
        if now["state"] != "waiting":
            now["since"] = stamp()
        now.update(state="waiting", seeded=False)
        now["for"] = ASKS.get(event["tool_name"], "permission")
        save(now)

    decision = ask(sid, event, native, shown_now)
    now = load(path)
    if now and now["state"] == "waiting" and now["for"] in ("permission", ASKS["AskUserQuestion"]):
        now.update(state="busy", since=stamp())
        now["for"] = ""
        save(now)
    if decision is None:
        return
    print(json.dumps({"hookSpecificOutput": {"hookEventName": "PermissionRequest", "decision": decision}}))


def main():
    event = json.load(sys.stdin)
    sid = str(event.get("session_id", ""))
    if not SAFE_ID.match(sid):
        return
    os.makedirs(OUT, mode=0o700, exist_ok=True)
    live = running()
    this_boot = boot()
    others = dict(live or {})
    others.pop(sid, None)

    if event.get("hook_event_name") == "SessionEnd":
        drop(sid)
    elif live is None or sid in live:  # not a session run by a script
        native = (live or {}).get(sid) or {"cwd": event.get("cwd")}
        if skipped(native.get("cwd")):
            drop(sid)
        else:
            rec = load(os.path.join(OUT, sid + ".json")) or fresh(sid, native, this_boot)
            rec.update(name=native.get("name") or rec.get("name", ""), window=window(native), link=link(native), boot=this_boot)
            rec["muted"] = bool(SKIP) and (rec.get("muted", False) or touches_skipped(event))
            apply(rec, event)
            if rec["muted"]:
                rec["last"] = ""
            save(rec)
            settle(sid, event)
            if event.get("hook_event_name") == "PermissionRequest":
                permission(sid, event, native, rec)
                return

    if live is None:
        return
    # the others: add those no hook has run in and remove those that have gone
    for other, native in others.items():
        have = load(os.path.join(OUT, other + ".json"))
        if (have is None or have.get("seeded")) and not skipped(native.get("cwd")):
            save(fresh(other, native, this_boot))
        elif have and (native.get("name") or have.get("name"), link(native)) != (have.get("name"), have.get("link")):
            save({**have, "name": native.get("name") or have.get("name"), "link": link(native)})  # renamed since it last did something
        elif have and have["state"] == "waiting" and have.get("for") == "permission" and native.get("status") == "busy" \
                and stamp(native.get("statusUpdatedAt") or 0) > have["since"]:
            # allowed in Claude Code, which no hook says until the tool has finished
            save({**have, "state": "busy", "for": "", "since": stamp(native["statusUpdatedAt"])})
    for n in os.listdir(OUT):
        m = re.match(r"^([\w-]+)\.json$", n)
        if m and m.group(1) not in live:
            os.remove(os.path.join(OUT, n))


if __name__ == "__main__":
    try:
        main()
    except Exception:  # a hook that fails would show an error in every session
        pass
