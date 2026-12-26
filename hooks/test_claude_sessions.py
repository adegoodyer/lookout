"""python3 -m unittest discover hooks - the hook run as Claude Code runs it, in a home folder of its own."""
import calendar
import json
import os
import subprocess
import sys
import tempfile
import time
import unittest

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "claude-sessions.py")


class Hook(unittest.TestCase):
    skip = "~/work"

    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.home = os.path.realpath(self.tmp.name)
        self.out = os.path.join(self.home, "out")
        self.repo = os.path.join(self.home, "src", "ledger")
        os.makedirs(os.path.join(self.repo, ".git"))
        os.makedirs(os.path.join(self.home, "work"))
        os.makedirs(os.path.join(self.home, "tmp"))
        os.makedirs(os.path.join(self.home, ".claude", "sessions"))
        self.native("one", "Fix the import", self.home + "/src")

    def tearDown(self):
        self.tmp.cleanup()

    def test_the_trail_has_when_it_worked_waited_and_finished(self):
        def age(minutes):  # as if all of it happened earlier
            path = os.path.join(self.out, "one.json")
            with open(path) as f:
                rec = json.load(f)
            back = lambda t: time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(calendar.timegm(time.strptime(t, "%Y-%m-%dT%H:%M:%SZ")) - minutes * 60))
            rec["since"], rec["trail"] = back(rec["since"]), [[k, back(t)] for k, t in rec["trail"]]
            with open(path, "w") as f:
                json.dump(rec, f)
        kinds = lambda rec: [k for k, _ in rec["trail"]]
        self.run_hook("UserPromptSubmit")
        age(5)
        self.assertEqual(kinds(self.run_hook("Stop", last_assistant_message="Shall I?"))[-2:], ["busy", "waiting"])
        age(5)
        self.run_hook("UserPromptSubmit")
        age(5)
        rec = self.run_hook("Stop", last_assistant_message="Tests are going.", background_tasks=[{}])
        self.assertEqual(kinds(rec)[-3:], ["busy", "waiting", "busy"])  # a task still going is work
        rec = self.run_hook("Stop", last_assistant_message="Done.")
        self.assertEqual(kinds(rec)[-1], "idle")
        self.assertEqual(rec["trail"], sorted(rec["trail"], key=lambda t: t[1]))
        age(24 * 60)
        self.assertEqual(kinds(self.run_hook("UserPromptSubmit")), ["idle", "busy"])  # what is too old is dropped

    def native(self, sid, name, cwd, pid=None, **more):
        d = {"pid": pid or os.getpid(), "sessionId": sid, "name": name, "cwd": cwd, "kind": "interactive",
             "entrypoint": "claude-vscode", "status": "idle", "statusUpdatedAt": 1798000000000, **more}
        with open(os.path.join(self.home, ".claude", "sessions", sid + ".json"), "w") as f:
            json.dump(d, f)

    def run_hook(self, name, sid="one", **more):
        env = {"HOME": self.home, "PATH": os.environ["PATH"], "TMPDIR": self.home + "/tmp", "OVERWATCH_SESSIONS_DIR": self.out, "OVERWATCH_SESSIONS_SKIP": self.skip, "OVERWATCH_PROMPTS_DIR": self.home + "/prompts"}
        event = {"hook_event_name": name, "session_id": sid, "cwd": self.home + "/src", **more}
        r = subprocess.run([sys.executable, HOOK], input=json.dumps(event), text=True, capture_output=True, env=env, timeout=10)
        self.assertEqual((r.returncode, r.stdout, r.stderr), (0, "", ""))
        try:
            with open(os.path.join(self.out, sid + ".json")) as f:
                return json.load(f)
        except OSError:
            return None

    def test_a_turn(self):
        rec = self.run_hook("UserPromptSubmit", prompt="private words")
        self.assertEqual((rec["name"], rec["state"], rec["window"]), ("Fix the import", "busy", "VS Code: src"))
        self.assertEqual(rec["link"], "vscode://file" + self.home + "/src/")
        rec = self.run_hook("PostToolUse", tool_name="Edit", tool_input={"file_path": self.repo + "/a.go", "new_string": "private code"})
        self.assertEqual(rec["path"], self.repo + "/a.go")
        rec = self.run_hook("PostToolUse", tool_name="Bash", tool_input={"command": "cd ~/src/ledger && make"})
        self.assertEqual(rec["path"], self.repo)
        rec = self.run_hook("PostToolUse", tool_name="Bash", tool_input={"command": "ls"})
        self.assertEqual(rec["path"], self.repo, "a folder that holds many repos says nothing")
        rec = self.run_hook("Stop", last_assistant_message="**Done.** All good.\n\nIt works. Shall I merge it?\n\n```\nkill 1?\n```", background_tasks=[{"id": "x"}])
        self.assertEqual((rec["state"], rec["last"], rec["asks"], rec["running"]), ("idle", "Shall I merge it?", True, 1))
        self.assertNotIn("private", json.dumps(rec))
        rec = self.run_hook("PostToolUse", tool_name="Bash", tool_input={"command": "ls"}, agent_id="a1")
        self.assertEqual(rec["state"], "idle", "a background agent's work isn't the session's")
        self.assertEqual(rec["running"], 1)
        path = os.path.join(self.out, "one.json")
        with open(path, "w") as f:
            json.dump({**rec, "since": "2026-01-01T00:00:00Z"}, f)
        self.assertGreater(self.run_hook("Stop", last_assistant_message="It ended, see [the notes](docs/a.md).")["since"], "2026-06", "a turn without tools is a new one")
        self.assertEqual(self.record()["last"], "It ended, see the notes.")
        self.assertEqual(os.stat(os.path.join(self.out, "one.json")).st_mode & 0o077, 0)

    def test_an_empty_chat(self):
        self.assertTrue(self.run_hook("SessionStart", source="startup")["empty"])
        self.assertFalse(self.run_hook("UserPromptSubmit")["empty"])
        rec = self.run_hook("SessionStart", source="compact")
        self.assertEqual((rec["state"], rec["empty"]), ("busy", False), "compacting goes on with the same turn")
        self.assertFalse(self.run_hook("Stop", last_assistant_message="Done.")["empty"])
        rec = self.run_hook("SessionStart", source="clear")
        self.assertEqual((rec["state"], rec["last"], rec["empty"]), ("idle", "", True))
        self.assertFalse(self.run_hook("SessionStart", source="resume")["empty"], "its conversation may wait for a reply")

    def test_waiting(self):
        self.run_hook("UserPromptSubmit")
        rec = self.run_hook("PreToolUse", tool_name="AskUserQuestion", tool_input={})
        self.assertEqual((rec["state"], rec["for"]), ("waiting", "an answer"))
        rec = self.run_hook("Notification", notification_type="permission_prompt")
        self.assertEqual(rec["for"], "an answer", "the first reason is the better one")
        rec = self.run_hook("PostToolUse", tool_name="AskUserQuestion", tool_input={})
        self.assertEqual((rec["state"], rec["for"]), ("busy", ""))
        rec = self.run_hook("Notification", notification_type="permission_prompt")
        self.assertEqual((rec["state"], rec["for"]), ("waiting", "permission"))
        self.assertEqual(self.run_hook("Notification", notification_type="auth_success")["state"], "waiting")

    def test_a_permission_given_in_claude_code(self):
        self.run_hook("Notification", notification_type="permission_prompt")
        self.native("two", "Another", self.repo)
        def one(at):
            self.native("one", "Fix the import", self.home + "/src", status="busy", statusUpdatedAt=at * 1000)
            self.run_hook("UserPromptSubmit", sid="two")
            return self.record()["state"]
        self.assertEqual(one(time.time() - 60), "waiting", "busy before it asked says nothing")
        self.assertEqual(one(time.time() + 5), "busy")

    def test_skipped_folders(self):
        self.native("two", "Work", self.home + "/work/app")
        self.assertIsNotNone(self.run_hook("UserPromptSubmit"))
        self.assertFalse(os.path.exists(os.path.join(self.out, "two.json")))
        self.assertIsNone(self.run_hook("UserPromptSubmit", sid="two"))
        self.run_hook("PostToolUse", tool_name="Bash", tool_input={"command": "ls ~/workshop"})
        self.assertEqual(self.run_hook("Stop", last_assistant_message="Mine.")["last"], "Mine.")
        for touch in ({"tool_name": "Bash", "tool_input": {"command": "git -C ~/work/app log"}}, {"tool_name": "Read", "tool_input": {"file_path": self.home + "/work/a"}}):
            self.run_hook("SessionEnd")
            self.run_hook("PostToolUse", **touch)
            rec = self.run_hook("Stop", last_assistant_message="what was read at work")
            self.assertEqual((rec["state"], rec["last"]), ("idle", ""))
            self.assertNotIn("work", rec["path"])
        self.run_hook("UserPromptSubmit")
        self.assertEqual(self.run_hook("Stop", last_assistant_message="more of it")["last"], "", "for the rest of the session")
        self.skip = ""
        self.assertEqual(self.run_hook("Stop", last_assistant_message="shown again")["last"], "shown again", "once nothing is skipped")

    def test_the_others(self):
        gone = subprocess.Popen(["true"])
        gone.wait()
        self.native("two", "Another", self.repo)
        self.run_hook("UserPromptSubmit")
        with open(os.path.join(self.out, "two.json")) as f:
            two = json.load(f)
        self.assertEqual((two["name"], two["state"], two["since"]), ("Another", "idle", "2026-12-23T04:26:40Z"))
        self.native("two", "Another", self.repo, pid=gone.pid)
        self.run_hook("UserPromptSubmit")
        self.assertEqual(sorted(os.listdir(self.out)), ["one.json"])
        self.native("script", "", self.repo, kind="print")
        self.assertIsNone(self.run_hook("Stop", sid="script"))
        self.assertIsNone(self.run_hook("SessionEnd"))

    @unittest.skipUnless(os.path.exists("/proc/self/task"), "needs /proc")
    def test_background_work_from_before_the_hook(self):
        session = subprocess.Popen(["bash", "-c", "bash -c 'sleep 20; : /shell-snapshots/' & sleep 20 & echo up; wait"], stdout=subprocess.PIPE, start_new_session=True)
        try:
            session.stdout.readline()
            self.native("two", "Another", self.repo, pid=session.pid)
            for _ in range(50):
                self.run_hook("UserPromptSubmit")
                with open(os.path.join(self.out, "two.json")) as f:
                    two = json.load(f)
                if two["running"]:
                    break
            self.assertEqual((two["state"], two["running"], two["seeded"]), ("idle", 1, True))
            rec = self.run_hook("PostToolUse", sid="two", tool_name="Read", tool_input={}, agent_id="a1")
            self.assertEqual((rec["state"], rec["running"]), ("idle", 1))
        finally:
            os.killpg(session.pid, 15)
            session.wait()
            session.stdout.close()

    def prompt(self, waiting=True, native={}, **more):
        env = {"HOME": self.home, "PATH": os.environ["PATH"], "TMPDIR": self.home + "/tmp", "OVERWATCH_SESSIONS_DIR": self.out, "OVERWATCH_SESSIONS_SKIP": self.skip, "OVERWATCH_PROMPTS_DIR": self.home + "/prompts"}
        event = {"hook_event_name": "PermissionRequest", "session_id": "one", "cwd": self.home + "/src", "tool_name": "Bash", "tool_input": {"command": "make \u202e x", "timeout": 5}, **more}
        p = subprocess.Popen([sys.executable, HOOK], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True, env=env)
        p.stdin.write(json.dumps(event))
        p.stdin.close()
        p.stdin = None
        if waiting:
            self.native("one", "Fix the import", self.home + "/src", status="waiting", **native)
        asked = self.home + "/prompts/asked"
        for _ in range(100 if waiting else 20):
            names = [n for n in os.listdir(asked) if not n.startswith(".")] if os.path.isdir(asked) else []
            if names or p.poll() is not None:
                break
            time.sleep(0.05)
        if not names:
            return p, None
        with open(os.path.join(asked, names[0])) as f:
            return p, json.load(f)

    def record(self):
        with open(os.path.join(self.out, "one.json")) as f:
            return json.load(f)

    def test_permission_prompts(self):
        for allow, want in ((True, {"behavior": "allow"}), (False, {"behavior": "deny", "message": "The user denied this from Overwatch."})):
            p, asked = self.prompt()
            self.assertEqual((asked["tool"], asked["session"], asked["too_long"]), ("Bash", "one", False))
            self.assertEqual(asked["fields"], [{"name": "command", "value": "make \\u202e x"}, {"name": "timeout", "value": "5"}], "nothing is hidden")
            self.assertEqual((self.record()["state"], self.record()["for"]), ("waiting", "permission"))
            with open(f"{self.home}/prompts/answers/{asked['id']}.json", "w") as f:
                json.dump({"id": asked["id"], "allow": allow}, f)
            out, err = p.communicate(timeout=10)
            self.assertEqual((json.loads(out)["hookSpecificOutput"], err), ({"hookEventName": "PermissionRequest", "decision": want}, ""))
            self.assertEqual(self.record()["state"], "busy")
            self.assertEqual(os.listdir(self.home + "/prompts/asked") + os.listdir(self.home + "/prompts/answers"), [])

    def test_questions(self):
        asked_of = {"questions": [
            {"question": "Which \u202e colour?", "header": "Colour", "multiSelect": False, "options": [{"label": "Red \u202e", "description": "warm"}, {"label": "Blue", "description": "cold"}]},
            {"question": "Which sizes?", "header": "Size", "multiSelect": True, "options": [{"label": "S"}, {"label": "M"}, {"label": "L"}]}]}
        p, asked = self.prompt(tool_name="AskUserQuestion", tool_input=asked_of)
        self.assertEqual((asked["fields"], asked["questions"][0]["question"], asked["questions"][1]["multi"]), ([], "Which \\u202e colour?", True))
        self.assertEqual((self.record()["state"], self.record()["for"]), ("waiting", "an answer"))
        path = f"{self.home}/prompts/answers/{asked['id']}.json"
        def give(**more):
            with open(path + "~", "w") as f:
                json.dump({"id": asked["id"], **more}, f)
            os.replace(path + "~", path)
        for wrong in ({"allow": True}, {"picks": [[0]], "texts": [""]}, {"picks": [[9], [0]], "texts": ["", ""]}, {"picks": [[0], []], "texts": ["", ""]}):
            give(**wrong)
            for _ in range(100):
                if not os.path.exists(path):
                    break
                time.sleep(0.05)
            self.assertIsNone(p.poll(), wrong)
        give(picks=[[0], [0, 2]], texts=["", "and XL"])
        out, err = p.communicate(timeout=10)
        self.assertEqual(json.loads(out)["hookSpecificOutput"]["decision"], {"behavior": "allow", "updatedInput": {**asked_of, "answers": {"Which \u202e colour?": "Red \u202e", "Which sizes?": "S, L, and XL"}}})
        self.assertEqual((err, self.record()["state"]), ("", "busy"))

    def test_a_prompt_answered_in_vs_code(self):
        p, asked = self.prompt()
        self.assertIsNotNone(asked)
        p.terminate()
        self.assertEqual(p.communicate(timeout=10), ("", ""))
        self.assertEqual((p.returncode, os.listdir(self.home + "/prompts/asked"), self.record()["state"]), (0, [], "busy"))

    def test_a_prompt_decided_by_claude_code(self):
        p, asked = self.prompt(waiting=False)
        self.assertIsNone(asked, "auto mode is still deciding")
        self.assertEqual(self.record()["state"], "idle")
        self.native("one", "Fix the import", self.home + "/src", status="waiting")
        for _ in range(100):
            if os.listdir(self.home + "/prompts/asked"):
                break
            time.sleep(0.05)
        self.assertEqual(self.record()["state"], "waiting")
        self.native("one", "Fix the import", self.home + "/src", status="busy")
        self.assertEqual(p.communicate(timeout=10), ("", ""))
        self.assertEqual((os.listdir(self.home + "/prompts/asked"), self.record()["state"]), ([], "busy"))

    def test_prompts_side_by_side(self):
        given = {"command": "make a"}
        p, asked = self.prompt(tool_input=given, agent_id="a1")
        self.run_hook("Stop")
        self.run_hook("PostToolUse", tool_name="Bash", tool_input={"command": "make b"})
        self.assertIsNone(p.poll(), "another call ended, and the turn, but an agent asks")
        self.run_hook("PostToolUse", tool_name="Bash", tool_input=given, agent_id="a1")
        self.assertEqual(p.communicate(timeout=10), ("", ""))
        self.assertEqual(os.listdir(self.home + "/prompts/asked"), [])

    def test_a_session_that_ends_while_it_asks(self):
        p, asked = self.prompt()
        os.remove(os.path.join(self.home, ".claude", "sessions", "one.json"))
        self.assertEqual(p.communicate(timeout=10), ("", ""))
        self.assertEqual(os.listdir(self.home + "/prompts/asked"), [])

    def test_prompts_that_stay_in_claude_code(self):
        long = {"command": "x" * 100_001}
        p, asked = self.prompt(tool_input=long)
        self.assertEqual((asked["too_long"], asked["fields"]), (True, []))
        p.terminate()
        p.communicate(timeout=10)
        for more in ({"tool_name": "ExitPlanMode", "tool_input": {"plan": "x"}}, {"tool_name": "mcp__x__y", "tool_input": {"deep": ["~/work/app"]}}):
            p, asked = self.prompt(**more)
            self.assertIsNone(asked, more)
            self.assertEqual(p.communicate(timeout=10), ("", ""))
        self.native("one", "In a terminal", self.home + "/src", entrypoint="cli")
        p, asked = self.prompt(native={"entrypoint": "cli"})
        self.assertIsNone(asked)
        p.communicate(timeout=10)
        self.native("one", "Fix the import", self.home + "/src")
        self.run_hook("PostToolUse", tool_name="Read", tool_input={"file_path": self.home + "/work/a"})
        p, asked = self.prompt()
        self.assertIsNone(asked, "it has seen a skipped folder")
        p.communicate(timeout=10)

    def test_nonsense(self):
        for text in ("", "[]", '{"session_id": "../../x"}'):
            r = subprocess.run([sys.executable, HOOK], input=text, text=True, capture_output=True, env={"HOME": self.home, "PATH": os.environ["PATH"]}, timeout=10)
            self.assertEqual((r.returncode, r.stdout, r.stderr), (0, "", ""))


if __name__ == "__main__":
    unittest.main()
