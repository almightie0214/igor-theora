"""Select checks for the actual merge result or the entire push."""

import json
import os
import re
import subprocess


ALL = {"linux", "windows", "web", "bundle", "installer", "build", "./..."}
# Only these literal arguments can reach the Go command lines.
TEST_PACKAGES = {"cmd/theora", "core/conversation", "core/permission", "core/sandbox", "core/taskloop"}


def checks(path):
    # Go sees new packages even outside the current source directories.
    if not path.endswith(".go"):
        if path.startswith("docs/") or ("/" not in path and path.endswith(".md")):
            return set()
        if path.startswith("web/"):
            if path in {"web/console_fixture.ts", "web/vitest.config.ts"} or re.fullmatch(r"web/[^/]+\.test\.tsx?", path):
                return {"web"}
            return {"web", "bundle", "installer"}
        if path in {
            "LICENSE", ".github/workflows/installer.yml", ".github/workflows/build-installer.yml",
            "installer/windows/NOTICE.txt", "installer/windows/bootstrap.ps1",
            "installer/windows/build.ps1", "installer/windows/bundle.cjs",
            "installer/windows/srt-lock.json", "installer/windows/test.ps1",
            "installer/windows/theora.iss",
        }:
            return {"installer"}
        if not path.startswith(("cmd/", "core/", "internal/", "installer/")) and path not in {"go.mod", "go.sum"}:
            return ALL

    if path.endswith(("_linux.go", "_linux_test.go")):
        jobs = {"linux"}
    elif path.startswith(("cmd/theora-app/", "installer/windows/")) or path.endswith(("_windows.go", "_windows_test.go")):
        jobs = {"windows"}
    else:
        jobs = {"linux", "windows"}
    package = path.rpartition("/")[0]
    if not path.endswith("_test.go"):
        jobs.add("build")
    if package in {"cmd/structurecheck", "internal/structurecheck"}:
        return jobs | {"./cmd/structurecheck", "./internal/structurecheck"}
    if path.endswith("_test.go") and package in TEST_PACKAGES:
        jobs.add("./" + package)
    else:
        jobs.add("./...")
    # The installation test also runs TestSRTDesktopTools in cmd/theora.
    if "windows" in jobs and (not path.endswith("_test.go") or package == "cmd/theora"):
        jobs.add("installer")
    return jobs


def already_passed(parents):
    # A successful run for the same head alone says nothing about the base.
    def api(path):
        return json.loads(subprocess.check_output(["gh", "api", "repos/{owner}/{repo}/" + path]))

    try:
        runs = api(f"actions/workflows/ci.yml/runs?event=pull_request&head_sha={parents[1]}&status=success")
        tree = subprocess.check_output(["git", "rev-parse", "HEAD^{tree}"], text=True).strip()
        for run in runs["workflow_runs"]:
            if run["conclusion"] != "success" or run["head_sha"] != parents[1]:
                continue
            match = re.fullmatch(r"PR #\d+ · ([0-9a-f]{40})", run["display_title"])
            if not match:
                continue
            tested = api("git/commits/" + match[1])
            if [p["sha"] for p in tested["parents"]] == parents and tested["tree"]["sha"] == tree:
                print("Already tested:", run["html_url"])
                return True
    except (subprocess.CalledProcessError, OSError, ValueError, KeyError) as error:
        print("Could not verify previous CI:", error)
    return False


def select():
    if os.environ["GITHUB_EVENT_NAME"] == "pull_request":
        base = "HEAD^1"
    else:
        base = os.environ["BEFORE"]
        parents = subprocess.check_output(["git", "show", "-s", "--format=%P"], text=True).split()
        if len(parents) == 2 and parents[0] == base and already_passed(parents):
            return set()
        if base not in parents:
            # A multi-commit or forced push may start outside the shallow checkout.
            if base == "0" * 40 or subprocess.run(["git", "fetch", "--depth=1", "origin", base]).returncode:
                return ALL
    paths = subprocess.check_output(["git", "diff", "--no-renames", "--name-only", "-z", base, "HEAD"])
    jobs = set()
    for path in paths.split(b"\0"):
        if path:
            jobs.update(checks(os.fsdecode(path)))
    return jobs


if __name__ == "__main__":
    jobs = select()
    packages = sorted(job for job in jobs if job.startswith("./"))
    if "./..." in packages:
        packages = ["./..."]
    steps = sorted(job for job in jobs if not job.startswith("./"))
    print("Checks:", steps, packages)
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
        print("checks=" + json.dumps(steps), file=output)
        print("packages=" + " ".join(packages), file=output)
        print("srt=" + str(bool(jobs & {"./...", "./cmd/theora", "./core/taskloop"})).lower(), file=output)
