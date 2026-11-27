import json
import os
import re


def _to_slash(p):
    return str(p or "").replace("\\", "/")


def _strip_param(seg):
    idx = seg.find("[")
    return seg[:idx] if idx >= 0 else seg


def _glob_seg_re(seg):
    out = ["^"]
    for ch in seg:
        if ch == "*":
            out.append("[^/]*")
        elif ch == "?":
            out.append("[^/]")
        else:
            out.append(re.escape(ch))
    out.append("$")
    return re.compile("".join(out))


def _match_path(pattern, file_path):
    if pattern.endswith("/"):
        return file_path.startswith(pattern)
    pat = pattern.split("/")
    segs = file_path.split("/")
    dp = [False] * (len(segs) + 1)
    dp[0] = True
    for i, p in enumerate(pat):
        nxt = [False] * (len(segs) + 1)
        if p == "**":
            req_one = i > 0 and i == len(pat) - 1
            seen = False
            for j in range(len(dp)):
                if not req_one:
                    seen = seen or dp[j]
                    nxt[j] = seen
                else:
                    if j > 0:
                        nxt[j] = seen
                    seen = seen or dp[j]
        else:
            rx = _glob_seg_re(p)
            for j, seg in enumerate(segs):
                if dp[j] and rx.match(seg):
                    nxt[j + 1] = True
        dp = nxt
    return dp[len(segs)]


def _match_any(patterns, file_path):
    return any(_match_path(p, file_path) for p in patterns)


def _nodeid_parts(nodeid, rel_dir):
    raw = _to_slash(nodeid)
    parts = raw.split("::")
    cmd_file = parts[0]
    while cmd_file.startswith("./"):
        cmd_file = cmd_file[2:]
    if rel_dir and rel_dir != ".":
        repo_file = rel_dir.rstrip("/") + "/" + cmd_file
    else:
        repo_file = cmd_file
    rest = parts[1:]
    base_rest = [_strip_param(s) for s in rest]
    base_id = "::".join([repo_file] + base_rest)
    full_id = "::".join([repo_file] + rest)
    return cmd_file, repo_file, base_id, full_id


class _TheoraPytestPlugin:
    def __init__(self):
        self.input_path = os.environ.get("THEORA_TEST_INPUT", "")
        self.events_path = os.environ.get("THEORA_TEST_EVENTS", "")
        self.unit_file = os.environ.get("THEORA_UNIT_FILE", "")
        self.cfg = {}
        if self.input_path:
            with open(self.input_path, "r", encoding="utf-8") as fh:
                self.cfg = json.load(fh)
        self.rel_dir = _to_slash(self.cfg.get("dir", "")).strip("/")
        self.is_all = bool(self.cfg.get("all", False))
        self.include = list(self.cfg.get("include") or [])
        self.exclude = list(self.cfg.get("exclude") or [])
        self.selected_ids = {c["id"] for c in (self.cfg.get("cases") or [])}
        self.expected = {}
        self.done = {}
        self.failed_ids = set()
        self.emitted_passed = set()

    def _emit(self, obj):
        if not self.events_path:
            return
        parent = os.path.dirname(self.events_path)
        if parent:
            os.makedirs(parent, exist_ok=True)
        with open(self.events_path, "a", encoding="utf-8") as fh:
            fh.write(json.dumps(obj, separators=(",", ":")) + "\n")
            fh.flush()

    def _unit(self, op, ident):
        if not self.unit_file or not ident:
            return
        clean = " ".join(str(ident).splitlines()).strip()
        if not clean:
            return
        parent = os.path.dirname(self.unit_file)
        if parent:
            os.makedirs(parent, exist_ok=True)
        with open(self.unit_file, "a", encoding="utf-8") as fh:
            fh.write(f"{op} {clean}\n")
            fh.flush()

    def pytest_collection_modifyitems(self, session, config, items):
        kept = []
        deselected = []
        for item in items:
            cmd_file, _repo_file, base_id, _full_id = _nodeid_parts(item.nodeid, self.rel_dir)
            if self.is_all:
                ok = True
                if self.include and not _match_any(self.include, cmd_file):
                    ok = False
                if ok and self.exclude and _match_any(self.exclude, cmd_file):
                    ok = False
            else:
                ok = base_id in self.selected_ids
            if ok:
                kept.append(item)
                self.expected[base_id] = self.expected.get(base_id, 0) + 1
            else:
                deselected.append(item)
        if deselected:
            items[:] = kept
            hook = getattr(config, "hook", None)
            if hook is not None and hasattr(hook, "pytest_deselected"):
                hook.pytest_deselected(items=deselected)

    def pytest_collectreport(self, report):
        if getattr(report, "failed", False):
            msg = getattr(report, "longreprtext", "") or str(getattr(report, "longrepr", "collect failed"))
            self._emit({"event": "pre_error", "message": msg})

    def pytest_internalerror(self, excrepr, excinfo=None):
        self._emit({"event": "pre_error", "message": str(excrepr)})

    def pytest_runtest_logstart(self, nodeid, location=None):
        _cmd_file, repo_file, base_id, full_id = _nodeid_parts(nodeid, self.rel_dir)
        self._unit("START", full_id)
        self._emit({"event": "start", "id": base_id, "file": repo_file, "test": full_id})

    def pytest_runtest_logreport(self, report):
        _cmd_file, repo_file, base_id, full_id = _nodeid_parts(report.nodeid, self.rel_dir)
        if getattr(report, "failed", False):
            self.failed_ids.add(base_id)
            excerpt = getattr(report, "longreprtext", "") or str(getattr(report, "longrepr", "test failed"))
            self._emit({"event": "fail", "id": base_id, "file": repo_file, "test": full_id, "excerpt": excerpt})
        if getattr(report, "when", "") == "teardown":
            self._unit("END", full_id)
            self.done[base_id] = self.done.get(base_id, 0) + 1
            want = self.expected.get(base_id, 1)
            if self.done[base_id] >= want and base_id not in self.failed_ids and base_id not in self.emitted_passed:
                self.emitted_passed.add(base_id)
                self._emit({"event": "pass", "id": base_id})

    def pytest_sessionfinish(self, session, exitstatus):
        self._emit({"event": "done", "exit_status": int(exitstatus)})


_PLUGIN = None


def pytest_configure(config):
    global _PLUGIN
    if not os.environ.get("THEORA_TEST_INPUT"):
        return
    _PLUGIN = _TheoraPytestPlugin()
    pm = getattr(config, "pluginmanager", None)
    if pm is not None:
        pm.register(_PLUGIN, "theora_pytest_plugin")
