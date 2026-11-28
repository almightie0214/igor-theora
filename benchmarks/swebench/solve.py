"""Run one Theora task inside an owned, disposable SWE-bench container."""

import argparse
import copy
from contextlib import closing
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import signal
import sqlite3
import subprocess
import time


FIELDS = {"instance_id", "repo", "base_commit", "problem_statement", "image"}
SETTINGS = {"roles", "limits", "tools", "cache", "retro", "judge", "models"}
INSTRUCTIONS = """Resolve the issue below autonomously using this checkout.
Use the issue text and repository only. Do not look up the upstream issue, pull
request, benchmark answers, hints, evaluation scripts, or evaluation test lists.
Reproduce the issue using existing tests or a test you write, implement the fix,
and run relevant tests. Official grading is separate and unavailable here.
Commands inherit the prepared testbed Python environment. Theora creates a new
worktree: before testing, verify the imported package comes from that worktree.
If editable installation still refers to /testbed, install the current worktree
with python -m pip install -e . --no-deps --no-build-isolation, then check again.
Compiled extensions may need rebuilding in the worktree. Do not claim a test of
the original /testbed checkout verifies your worktree. Prefer python -m pytest
where appropriate. Do not modify Theora configuration or add a Theora gate or
design document. Report an environment blocker honestly; do not request hints.

Issue:
"""


def write_json(path, data):
    path.write_text(json.dumps(data, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def load_instance(path):
    row = json.loads(path.read_text(encoding="utf-8"))
    if not isinstance(row, dict) or set(row) != FIELDS:
        raise ValueError("Solver input must contain only the five allowed problem fields")
    patterns = {"instance_id": r"[A-Za-z0-9][A-Za-z0-9_.-]{0,159}",
                "repo": r"[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*",
                "base_commit": r"[0-9a-f]{40}",
                "image": r"(?:docker\.io/)?swebench/[a-z0-9][a-z0-9._-]*(?::[A-Za-z0-9_.-]+|@sha256:[0-9a-f]{64})?"}
    for key, pattern in patterns.items():
        if not isinstance(row[key], str) or not re.fullmatch(pattern, row[key]):
            raise ValueError("Invalid solver input field: " + key)
    if not isinstance(row["problem_statement"], str) or not row["problem_statement"].strip():
        raise ValueError("Empty problem statement")
    return row


GOAL_ID = "G-1"
TASK_ID = "T-1"


def make_goal(row):
    spec = INSTRUCTIONS + row["problem_statement"]
    if len(spec.encode("utf-8")) > 65536:
        raise ValueError("Issue plus benchmark instructions exceeds Theora's 64 KiB spec limit")
    return {"title": row["instance_id"][:40], "spec": spec,
            "tasks": [{"title": "Resolve the issue", "spec": spec,
                       "touches": ["."], "allowed": ["."]}]}


def effective_settings(original):
    settings = {key: copy.deepcopy(value) for key, value in original.items() if key in SETTINGS}
    allow = settings.setdefault("tools", {}).setdefault("run_allow", [])
    for argv in [["python"], ["python3"], ["pytest"], ["git", "status"],
                 ["git", "diff"], ["git", "log"]]:
        if argv not in allow:
            allow.append(argv)
    settings.setdefault("retro", {})["every"] = "off"
    return settings


def configure(input_dir):
    config = Path.home() / ".theora" / "config"
    config.mkdir(parents=True, exist_ok=True)
    settings = effective_settings(json.loads((input_dir / "settings.json").read_text()))
    write_json(config / "theora.json", settings)
    for source in (input_dir / "auth").iterdir():
        if source.is_symlink() or not source.is_file():
            raise ValueError("Credential inputs must be regular files")
        if not (re.fullmatch(r"[a-z][a-z0-9-]*-auth(?:-[0-9]+)?\.json", source.name)
                or source.name in {"accounts.json", "judge.json"}):
            raise ValueError("Unexpected credential filename")
        target = config / source.name
        shutil.copyfile(source, target)
        target.chmod(0o600)
    return settings


def command(argv, repo, timeout=60, log=None):
    result = subprocess.run(argv, cwd=repo, capture_output=True, timeout=timeout)
    if log is not None:
        log.write(result.stdout + result.stderr)
        log.flush()
    if result.returncode:
        raise RuntimeError(f"{Path(argv[0]).name} {argv[1]} exited {result.returncode}")
    return result.stdout


def git(repo, *args):
    return command(["git", "-c", "safe.directory=" + str(repo), *args], repo)


def require_git(repo):
    version = git(repo, "--version").decode().strip()
    match = re.match(r"git version (\d+)\.(\d+)(?:\.|$)", version)
    if match is None or tuple(map(int, match.groups())) < (2, 36):
        raise RuntimeError("Theora requires Git 2.36 or newer; use the solver image layer (found " + version + ")")
    return version


def prepare_repo(repo, binary, base_commit, log):
    git(repo, "merge-base", "--is-ancestor", base_commit, "HEAD")
    image_head = git(repo, "rev-parse", "HEAD").decode().strip()
    if git(repo, "status", "--porcelain", "--untracked-files=no").strip():
        raise ValueError("Official image has uncommitted tracked changes")
    had_gate = (repo / "theora.gate.json").exists()
    git(repo, "checkout", "-B", "main")
    for remote in git(repo, "remote").decode().splitlines():
        git(repo, "remote", "remove", remote)
    for key in ("branch.main.remote", "branch.main.merge"):
        result = subprocess.run(["git", "config", "--unset-all", key], cwd=repo, capture_output=True)
        if result.returncode not in (0, 5):
            raise RuntimeError("Cannot remove integration upstream configuration")
    git(repo, "config", "--global", "--add", "safe.directory", str(repo))
    git(repo, "config", "user.name", "SWE-bench preparation")
    git(repo, "config", "user.email", "swebench@local")
    command([str(binary), "project", "add", str(repo), "--name", "swebench"], repo, log=log)
    gate = repo / "theora.gate.json"
    if not had_gate and gate.exists():
        git(repo, "rm", "--", "theora.gate.json")
        git(repo, "commit", "-m", "Remove generated benchmark gate")
    return image_head, git(repo, "rev-parse", "HEAD").decode().strip()


def task_snapshot(database, goal_id=GOAL_ID, task_id=TASK_ID):
    if not database.exists():
        return None
    with closing(sqlite3.connect(database.resolve().as_uri() + "?mode=ro", uri=True)) as conn:
        conn.row_factory = sqlite3.Row
        row = conn.execute("SELECT status, blocked_reason, merged_commit FROM tasks "
                           "WHERE goal_id=? AND id=?", (goal_id, task_id)).fetchone()
        return dict(row) if row else None


def export_patch(repo, prepared_base, status, merged_commit, goal_id=GOAL_ID):
    if status != "done":
        return b""
    if not re.fullmatch(r"[0-9a-f]{40}", merged_commit or ""):
        raise ValueError("Completed task has no full merged commit")
    git(repo, "merge-base", "--is-ancestor", prepared_base, merged_commit)
    changed = git(repo, "diff", "--name-only", "-z", prepared_base, merged_commit).split(b"\0")
    generated_design = ("docs/design/" + goal_id + ".md").encode()
    if any(path in (b".theora", b"theora.gate.json", generated_design)
           or path.startswith(b".theora/") for path in changed):
        raise ValueError("Final patch contains Theora runtime or preparation files")
    return git(repo, "diff", "--binary", "--full-index", prepared_base, merged_commit, "--")


def export_rows(database, output):
    if not database.exists():
        return
    with closing(sqlite3.connect(database.resolve().as_uri() + "?mode=ro", uri=True)) as conn:
        conn.row_factory = sqlite3.Row
        for table in ("runs", "judge_usage"):
            rows = [dict(row) for row in conn.execute("SELECT * FROM " + table + " ORDER BY id")]
            write_json(output / (table + ".json"), rows)
        with (output / "events.jsonl").open("w", encoding="utf-8") as stream:
            for row in conn.execute("SELECT * FROM events ORDER BY seq"):
                stream.write(json.dumps(dict(row), ensure_ascii=False) + "\n")


def wait_for_task(process, database, goal_id, deadline, task_id=TASK_ID):
    snapshot = None
    while True:
        snapshot = task_snapshot(database, goal_id, task_id)
        if snapshot and snapshot["status"] == "done":
            return "done", snapshot
        if process.poll() is not None:
            return "engine_exit", snapshot
        if time.monotonic() >= deadline:
            return "timeout", snapshot
        time.sleep(1)


def stop_process(process, binary, goal_id, repo, log):
    if process is None:
        return
    if process.poll() is None:
        try:
            command([str(binary), "stop", goal_id, "--project", str(repo)], repo, timeout=15, log=log)
        except (RuntimeError, subprocess.TimeoutExpired):
            pass
    try:
        os.killpg(process.pid, signal.SIGTERM)
        process.wait(timeout=10)
    except ProcessLookupError:
        pass
    except subprocess.TimeoutExpired:
        os.killpg(process.pid, signal.SIGKILL)
        process.wait(timeout=5)


def run(input_file, output, timeout):
    started = time.monotonic()
    row = load_instance(input_file)
    repo, input_dir = Path("/testbed"), input_file.parent
    binary, database = input_dir / "theora", repo / ".theora/data/core.sqlite3"
    output.mkdir(parents=True, exist_ok=True)
    if (output / "result.json").exists():
        raise ValueError("Refusing to overwrite a previous result")
    goal = make_goal(row)
    goal_id = GOAL_ID
    result = {"instance_id": row["instance_id"], "goal_id": goal_id, "status": "error"}
    process, patch = None, b""
    with (output / "engine.log").open("wb") as log:
        try:
            if not repo.is_dir() or not binary.is_file():
                raise ValueError("Missing prepared /testbed or Theora Linux binary")
            binary.chmod(0o755)
            result["git_version"] = require_git(repo)
            write_json(output / "effective-settings.json", configure(input_dir))
            result["theora_version"] = command([str(binary), "version"], repo).decode().strip()
            image_head, prepared = prepare_repo(repo, binary, row["base_commit"], log)
            result.update(image_head=image_head, prepared_base=prepared)
            goal_file = input_dir / "goal.json"
            write_json(goal_file, goal)
            command([str(binary), "goal", "add", str(goal_file), "--project", str(repo)], repo, log=log)
            process = subprocess.Popen([str(binary), "run", "--start", "--project", str(repo)],
                                       cwd=repo, stdout=log, stderr=log, start_new_session=True)
            status, snapshot = wait_for_task(process, database, goal_id, started + timeout, TASK_ID)
            result.update(status=status, task=snapshot)
            result["merged_commit"] = (snapshot or {}).get("merged_commit")
            patch = export_patch(repo, prepared, status, result["merged_commit"], goal_id)
        except Exception as exc:
            result.update(status="error", error=f"{type(exc).__name__}: {exc}")
        finally:
            try:
                stop_process(process, binary, goal_id, repo, log)
            except Exception as exc:
                result["stop_error"] = f"{type(exc).__name__}: {exc}"
    try:
        export_rows(database, output)
    except Exception as exc:
        result["trace_error"] = f"{type(exc).__name__}: {exc}"
    (output / "patch.diff").write_bytes(patch)
    result.update(wall_seconds=round(time.monotonic() - started, 3),
                  patch_sha256=hashlib.sha256(patch).hexdigest())
    write_json(output / "result.json", result)
    return 0 if result["status"] == "done" else 1


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--input", type=Path, required=True)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--timeout", type=int, default=1800)
    args = parser.parse_args()
    if os.environ.get("THEORA_SWEBENCH_CONTAINER") != "1":
        parser.error("This entry point runs only inside the benchmark's owned Docker container")
    if args.timeout <= 0:
        parser.error("--timeout must be positive")
    return run(args.input.resolve(), args.output.resolve(), args.timeout)


if __name__ == "__main__":
    raise SystemExit(main())
