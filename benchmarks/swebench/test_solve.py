"""Container-side contracts without Docker, credentials, or model calls."""

from contextlib import closing
import json
from pathlib import Path
import sqlite3
import subprocess
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

import solve


class SolverContracts(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)

    def git(self, *args):
        return subprocess.check_output(["git", *args], cwd=self.root).decode().strip()

    def make_repo(self):
        self.git("init", "-q", "-b", "main")
        self.git("config", "user.name", "Test")
        self.git("config", "user.email", "test@local")
        (self.root / "module.py").write_text("value = 1\n")
        self.git("add", "module.py")
        self.git("commit", "-qm", "image source")

    def test_patch_contains_committed_fix_and_new_file_only(self):
        self.make_repo()
        (self.root / ".gitignore").write_text(".theora/\n")
        self.git("add", ".gitignore")
        self.git("commit", "-qm", "Theora preparation")
        prepared = self.git("rev-parse", "HEAD")
        (self.root / "module.py").write_text("value = 2\n")
        (self.root / "test_module.py").write_text("assert 2 == 2\n")
        self.git("add", "module.py", "test_module.py")
        self.git("commit", "-qm", "fix")
        final = self.git("rev-parse", "HEAD")
        self.assertEqual(self.git("diff"), "")
        patch = solve.export_patch(self.root, prepared, "done", final)
        self.assertIn(b"+value = 2", patch)
        self.assertIn(b"new file mode", patch)
        self.assertNotIn(b".gitignore", patch)
        self.git("checkout", "-q", prepared)
        subprocess.run(["git", "apply", "--check", "-"], cwd=self.root,
                       input=patch, check=True)

    def test_unfinished_run_never_submits_candidate(self):
        self.assertEqual(solve.export_patch(self.root, "", "timeout", ""), b"")
        self.assertEqual(solve.export_patch(self.root, "", "engine_exit", ""), b"")

    def test_done_without_commit_or_with_runtime_files_is_rejected(self):
        self.make_repo()
        prepared = self.git("rev-parse", "HEAD")
        with self.assertRaises(ValueError):
            solve.export_patch(self.root, prepared, "done", "")
        runtime = self.root / ".theora" / "data.json"
        runtime.parent.mkdir()
        runtime.write_text("{}")
        self.git("add", ".theora/data.json")
        self.git("commit", "-qm", "invalid runtime artifact")
        with self.assertRaises(ValueError):
            solve.export_patch(self.root, prepared, "done", self.git("rev-parse", "HEAD"))

    def test_task_snapshot_distinguishes_done_and_maestro_blocked(self):
        db = self.root / "run.sqlite3"
        self.assertIsNone(solve.task_snapshot(db, "G-1"))
        with closing(sqlite3.connect(db)) as conn, conn:
            conn.execute("CREATE TABLE tasks (goal_id TEXT, id TEXT, status TEXT, "
                         "blocked_reason TEXT, merged_commit TEXT)")
            conn.execute("INSERT INTO tasks VALUES (?, ?, ?, ?, ?)",
                         ("G-1", "T-1", "blocked", "review_rejected", None))
        self.assertEqual(solve.task_snapshot(db)["status"], "blocked")
        self.assertEqual(solve.task_snapshot(db, "G-1", "T-1")["status"], "blocked")
        with closing(sqlite3.connect(db)) as conn, conn:
            conn.execute("UPDATE tasks SET status='done', merged_commit=?", ("a" * 40,))
        self.assertEqual(solve.task_snapshot(db, "G-1")["merged_commit"], "a" * 40)
        self.assertIsNone(solve.task_snapshot(db, "G-2"))
        self.assertIsNone(solve.task_snapshot(db, "G-1", "T-2"))

    def test_wait_allows_maestro_to_continue_a_blocked_task(self):
        db = self.root / "run.sqlite3"
        with closing(sqlite3.connect(db)) as conn, conn:
            conn.execute("CREATE TABLE tasks (goal_id TEXT, id TEXT, status TEXT, "
                         "blocked_reason TEXT, merged_commit TEXT)")
            conn.execute("INSERT INTO tasks VALUES ('G-1', 'T-1', 'blocked', 'review', NULL)")

        def finish(_):
            with closing(sqlite3.connect(db)) as conn, conn:
                conn.execute("UPDATE tasks SET status='done', merged_commit=?", ("a" * 40,))

        with patch.object(solve.time, "sleep", side_effect=finish):
            status, row = solve.wait_for_task(SimpleNamespace(poll=lambda: None), db,
                                             "G-1", float("inf"))
        self.assertEqual(status, "done")
        self.assertEqual(row["merged_commit"], "a" * 40)

    def test_solver_metadata_cannot_be_submitted_as_fix(self):
        self.make_repo()
        prepared = self.git("rev-parse", "HEAD")
        for rel in ("theora.gate.json", "docs/design/G-1.md"):
            with self.subTest(rel=rel):
                target = self.root / rel
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text("{}")
                self.git("add", rel)
                self.git("commit", "-qm", "invalid generated metadata")
                with self.assertRaises(ValueError):
                    solve.export_patch(self.root, prepared, "done", self.git("rev-parse", "HEAD"), "G-1")
                self.git("reset", "--hard", "-q", prepared)

    def test_stop_process_targets_numeric_goal_id(self):
        binary = self.root / "theora"
        proc = SimpleNamespace(pid=4242, poll=lambda: None, wait=lambda timeout=10: 0)
        with patch.object(solve, "command") as cmd, patch.object(solve.os, "killpg", create=True) as killpg:
            solve.stop_process(proc, binary, solve.GOAL_ID, self.root, None)
        cmd.assert_called_once_with([str(binary), "stop", "G-1", "--project", str(self.root)],
                                    self.root, timeout=15, log=None)
        killpg.assert_called_once()

    def test_input_rejects_extra_evaluation_fields_and_option_values(self):
        row = {"instance_id": "sympy__sympy-20590", "repo": "sympy/sympy",
               "base_commit": "a" * 40, "problem_statement": "Fix this issue.",
               "image": "swebench/sweb.eval.x86_64.sympy_1776_sympy-20590:latest"}
        path = self.root / "input.json"
        path.write_text(json.dumps(row))
        self.assertEqual(solve.load_instance(path), row)
        goal = solve.make_goal(row)
        self.assertNotIn("id", goal)
        self.assertEqual(goal["title"], row["instance_id"])
        self.assertNotIn("id", goal["tasks"][0])
        self.assertEqual(goal["tasks"][0]["allowed"], ["."])
        self.assertNotIn("design", goal)
        self.assertIn(row["problem_statement"], goal["tasks"][0]["spec"])
        long_id = "scikit-learn__scikit-learn-12345-very-long-instance-name"
        long_goal = solve.make_goal({**row, "instance_id": long_id})
        self.assertNotIn("id", long_goal)
        self.assertNotIn("id", long_goal["tasks"][0])
        self.assertEqual(len(long_goal["title"]), 40)
        self.assertEqual(long_goal["title"], long_id[:40])
        docker_io_row = {**row, "image": "docker.io/" + row["image"]}
        path.write_text(json.dumps(docker_io_row))
        self.assertEqual(solve.load_instance(path), docker_io_row)
        for field, value in [("test_patch", "hidden"), ("instance_id", "../escape"),
                             ("base_commit", "--upload-pack=command"),
                             ("repo", "--config"), ("image", "-evil")]:
            with self.subTest(field=field):
                path.write_text(json.dumps({**row, field: value}))
                with self.assertRaises(ValueError):
                    solve.load_instance(path)

    def test_settings_preserve_review_choices_without_mutating_input(self):
        original = {"roles": {"reviewer": {"provider": "codex", "model": "chosen"}},
                    "tools": {"run_allow": [["go"]]}, "retro": {"every": "1d"}}
        result = solve.effective_settings(original)
        self.assertEqual(result["roles"], original["roles"])
        self.assertIn(["python"], result["tools"]["run_allow"])
        self.assertEqual(result["retro"]["every"], "off")
        self.assertEqual(original["retro"]["every"], "1d")
        self.assertEqual(original["tools"]["run_allow"], [["go"]])

    def test_git_minimum_is_checked_before_project_or_model_start(self):
        row = {"instance_id": "sympy__sympy-20590", "repo": "sympy/sympy",
               "base_commit": "a" * 40, "problem_statement": "Fix this issue.",
               "image": "swebench/example:latest"}
        input_file, output = self.root / "input.json", self.root / "out"
        input_file.write_text(json.dumps(row))
        (self.root / "theora").write_bytes(b"fixture")
        with patch.object(solve, "Path", side_effect=lambda p: self.root if p == "/testbed" else Path(p)), \
             patch.object(solve, "git", return_value=b"git version 2.34.1\n"), \
             patch.object(solve, "configure") as configure, \
             patch.object(solve, "prepare_repo") as prepare, \
             patch.object(solve.subprocess, "Popen") as engine:
            code = solve.run(input_file, output, 60)
        self.assertEqual(code, 1)
        result = json.loads((output / "result.json").read_text())
        self.assertEqual(result["goal_id"], "G-1")
        self.assertEqual(result["status"], "error")
        self.assertIn("2.36", result["error"])
        self.assertEqual((output / "patch.diff").read_bytes(), b"")
        configure.assert_not_called()
        prepare.assert_not_called()
        engine.assert_not_called()

    def test_supported_git_version_is_returned_for_run_metadata(self):
        for version in ["git version 2.36.0", "git version 2.56.0", "git version 3.0.0"]:
            with self.subTest(version=version), patch.object(solve, "git", return_value=version.encode()):
                self.assertEqual(solve.require_git(self.root), version)


if __name__ == "__main__":
    unittest.main()
