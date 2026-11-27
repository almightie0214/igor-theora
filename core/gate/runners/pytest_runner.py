import json
import os
import re


def _to_slash(p):
    return str(p or "").replace("\\", "/")


def _strip_param(seg):
    idx = seg.find("[")
    return seg[:idx] if idx >= 0 else seg


def _norm_key(s):
    return s.lower() if os.name == "nt" else s


def _is_within(path, root):
    try:
        rel = os.path.relpath(path, root)
    except ValueError:
        return False
    return rel == "." or (rel != ".." and not rel.startswith(".." + os.sep))


class _TheoraPytestPlugin:
    def __init__(self, config):
        self.input_path = os.environ.get("THEORA_TEST_INPUT", "")
        self.events_path = os.environ.get("THEORA_TEST_EVENTS", "")
        self.unit_file = os.environ.get("THEORA_UNIT_FILE", "")
        self.cfg = {}
        if self.input_path:
            with open(self.input_path, "r", encoding="utf-8") as fh:
                self.cfg = json.load(fh)
        self.rootpath = os.path.abspath(str(getattr(config, "rootpath", os.getcwd())))
        self.repo_root = os.path.abspath(self.cfg.get("repo_root") or os.getcwd())
        self.cmd_dir = os.path.abspath(os.getcwd())
        self.is_all = bool(self.cfg.get("all", False))
        self.filter_files = bool(self.cfg.get("filter_files", False))
        self.inc_res = [re.compile(p) for p in (self.cfg.get("include_regexes") or [])]
        self.exc_res = [re.compile(p) for p in (self.cfg.get("exclude_regexes") or [])]
        self.selected_by_key = {
            _norm_key(c["id"]): c["id"] for c in (self.cfg.get("cases") or []) if c.get("id")
        }
        self.node_cache = {}
        self.expected = {}
        self.done = {}
        self.failed_ids = set()
        self.errored_ids = set()
        self.emitted_passed = set()

    def _resolve_node(self, nodeid, item_path=None):
        if item_path is None and nodeid in self.node_cache:
            return self.node_cache[nodeid]
        parts = _to_slash(nodeid).split("::")
        file_part = parts[0]
        rest = parts[1:]
        if item_path is not None:
            abs_file = os.path.abspath(str(item_path))
        else:
            abs_file = os.path.abspath(os.path.join(self.rootpath, file_part))
        repo_file = _to_slash(os.path.relpath(abs_file, self.repo_root))
        while repo_file.startswith("./"):
            repo_file = repo_file[2:]
        base_rest = [_strip_param(s) for s in rest]
        base_id = "::".join([repo_file] + base_rest)
        if not self.is_all:
            base_id = self.selected_by_key.get(_norm_key(base_id), base_id)
        full_id = "::".join([repo_file] + rest)
        info = (abs_file, repo_file, base_id, full_id)
        self.node_cache[nodeid] = info
        return info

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

    def _is_allowed_in_all(self, abs_file):
        if not _is_within(abs_file, self.cmd_dir):
            return False
        if not self.filter_files:
            return True
        rel = _to_slash(os.path.relpath(abs_file, self.cmd_dir))
        while rel.startswith("./"):
            rel = rel[2:]
        if self.inc_res and not any(r.search(rel) for r in self.inc_res):
            return False
        if self.exc_res and any(r.search(rel) for r in self.exc_res):
            return False
        return True

    def pytest_ignore_collect(self, collection_path, config):
        if not self.is_all:
            return None
        p = os.path.abspath(str(collection_path))
        if os.path.isfile(p) and not self._is_allowed_in_all(p):
            return True
        return None

    def pytest_collection_modifyitems(self, session, config, items):
        kept = []
        deselected = []
        for item in items:
            abs_file, _repo_file, base_id, _full_id = self._resolve_node(
                item.nodeid, getattr(item, "path", None)
            )
            if self.is_all:
                ok = self._is_allowed_in_all(abs_file)
            else:
                ok = _norm_key(base_id) in self.selected_by_key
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
        _abs_file, repo_file, base_id, full_id = self._resolve_node(nodeid)
        self._unit("START", full_id)
        self._emit({"event": "start", "id": base_id, "file": repo_file, "test": full_id})

    def pytest_runtest_logreport(self, report):
        _abs_file, repo_file, base_id, full_id = self._resolve_node(report.nodeid)
        when = getattr(report, "when", "")
        if getattr(report, "failed", False):
            excerpt = getattr(report, "longreprtext", "") or str(getattr(report, "longrepr", "test failed"))
            if when == "call":
                self.failed_ids.add(base_id)
                self._emit({"event": "fail", "id": base_id, "file": repo_file, "test": full_id, "excerpt": excerpt})
            else:
                self.errored_ids.add(base_id)
                self._emit({"event": "pre_error", "message": excerpt})
        if when == "teardown":
            self._unit("END", full_id)
            self.done[base_id] = self.done.get(base_id, 0) + 1
            want = self.expected.get(base_id, 1)
            if (
                self.done[base_id] >= want
                and base_id not in self.failed_ids
                and base_id not in self.errored_ids
                and base_id not in self.emitted_passed
            ):
                self.emitted_passed.add(base_id)
                self._emit({"event": "pass", "id": base_id})

    def pytest_sessionfinish(self, session, exitstatus):
        incomplete = any(
            self.done.get(base_id, 0) < want
            for base_id, want in self.expected.items()
        )
        self._emit({"event": "done", "exit_status": int(exitstatus), "incomplete": incomplete})


_PLUGIN = None


def pytest_configure(config):
    global _PLUGIN
    if not os.environ.get("THEORA_TEST_INPUT"):
        return
    _PLUGIN = _TheoraPytestPlugin(config)
    pm = getattr(config, "pluginmanager", None)
    if pm is not None:
        pm.register(_PLUGIN, "theora_pytest_plugin")
