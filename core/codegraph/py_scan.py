import ast
import builtins

BUILTIN_NAMES = frozenset(dir(builtins))
BUILTIN_TYPES = frozenset({"str", "bytes", "bytearray", "int", "float", "complex", "bool", "list", "dict", "set", "frozenset", "tuple", "object", "type", "slice", "range", "memoryview"})
DYNAMIC_BUILTINS = frozenset({"getattr", "__import__", "globals", "locals", "vars"})
MATCH_AS_NODE = getattr(ast, "MatchAs", None)
MATCH_NAME_NODES = tuple(t for t in (MATCH_AS_NODE, getattr(ast, "MatchStar", None)) if t)
MATCH_MAP_NODE = getattr(ast, "MatchMapping", None)
LITERAL_TYPES = (ast.Constant, ast.List, ast.Dict, ast.Set, ast.Tuple, ast.JoinedStr)
LIT_TYPE_NAMES = {ast.List: "list", ast.Dict: "dict", ast.Set: "set", ast.Tuple: "tuple", ast.JoinedStr: "str"}
BINDING_PREFIX = {"mimp": "$mi:%d", "limp": "$li:%d", "mod": "$m:%s", "mvar": "$mv:%s", "cls": "$c:%s"}


def is_type_checking(test):
    return (isinstance(test, ast.Name) and test.id == "TYPE_CHECKING") or (isinstance(test, ast.Attribute) and test.attr == "TYPE_CHECKING")


def is_docstring(stmt):
    return isinstance(stmt, ast.Expr) and isinstance(stmt.value, ast.Constant) and isinstance(stmt.value.value, str)


def attr_chain(node):
    parts, cur = [], node
    while isinstance(cur, ast.Attribute):
        parts.append(cur.attr)
        cur = cur.value
    return ([cur.id] + parts[::-1]) if isinstance(cur, ast.Name) else None


def merge_type_str(existing, added):
    parts = [p for p in (existing.split("|") if existing else []) if p]
    for p in (added.split("|") if added else []):
        if p and p not in parts:
            parts.append(p)
    return "|".join(parts)


def expr_type_name(node):
    if node is None:
        return ""
    if isinstance(node, ast.Constant) and isinstance(node.value, str):
        return node.value.strip()
    if chain := attr_chain(node):
        name = ".".join(chain)
        return "?" if name in ("Any", "typing.Any", "type", "typing.Type", "Type", "TypeAlias", "typing.TypeAlias") else name
    if isinstance(node, ast.BinOp) and isinstance(node.op, ast.BitOr):
        return _union_type_names((node.left, node.right))
    return _subscript_type_name(node) if isinstance(node, ast.Subscript) else ""


def _union_type_names(nodes):
    out = ""
    for item in nodes:
        if (name := expr_type_name(item)) and name != "None":
            out = merge_type_str(out, name)
    return out


def _subscript_type_name(node):
    chain = attr_chain(node.value)
    leaf = chain[-1] if chain else ""
    if leaf in ("Optional", "Annotated", "type", "Type", "ClassVar", "Final"):
        sl = node.slice.elts[0] if isinstance(node.slice, ast.Tuple) and node.slice.elts else node.slice
        inner = expr_type_name(sl)
        return "?" if (leaf in ("type", "Type") and inner == "object") else inner
    return _union_type_names(node.slice.elts) if leaf == "Union" and isinstance(node.slice, ast.Tuple) else expr_type_name(node.value)


def static_prefix(node):
    if isinstance(node, ast.Constant) and isinstance(node.value, str):
        return node.value
    if isinstance(node, ast.JoinedStr) and node.values:
        return static_prefix(node.values[0])
    return static_prefix(node.left) if isinstance(node, ast.BinOp) and isinstance(node.op, ast.Add) else ""


def child_symtable(parent_st, name, lineno, kind):
    if parent_st is None:
        return None
    children = parent_st.get_children()
    return next((c for c in children if c.get_name() == name and c.get_lineno() == lineno), None) or next((c for c in children if c.get_name() == name and c.get_type() == kind), None)


def symbol_scope(name, st_chain):
    innermost = st_chain[-1] if st_chain else None
    for st in reversed(st_chain[1:]):
        if st is not innermost and st.get_type() == "class":
            continue
        try:
            sym = st.lookup(name)
        except KeyError:
            continue
        if sym.is_declared_global() or sym.is_global():
            return "global"
        if sym.is_imported() and sym.is_local():
            return "local_import"
        if sym.is_local() or sym.is_parameter():
            return "local"
    return "global"


def collect_imports(node, type_only=False):
    if isinstance(node, ast.Import):
        return [{"kind": "import", "module": a.name, "name": "", "alias": a.asname or a.name.split(".", 1)[0], "level": 0, "type_only": type_only} for a in node.names]
    if isinstance(node, ast.ImportFrom):
        return [{"kind": "from", "module": node.module or "", "name": a.name, "alias": a.asname or a.name, "level": node.level or 0, "type_only": type_only} for a in node.names]
    return []


def encode_bindings(bset):
    return sorted(("%s:%s" % (b[0], b[1])) if len(b) > 1 else b[0] for b in bset)


def merge_states(states):
    mb, mt, mv = {}, {}, {}
    for bmap, tmap, vmap in states:
        for k, v in bmap.items():
            mb[k] = mb[k] | v if k in mb else v
        for dst, src in ((mt, tmap), (mv, vmap)):
            for k, v in src.items():
                dst[k] = merge_type_str(dst.get(k, ""), v)
    return mb, mt, mv


def _attr_dynamic_kind(imp, attr):
    if not imp or imp["kind"] != "import":
        return ""
    if attr == "import_module" and (imp["module"] == "importlib" or (imp["alias"] == "importlib" and imp["module"].startswith("importlib."))):
        return "import_module"
    return attr if imp["module"] == "builtins" and attr in DYNAMIC_BUILTINS else ""


def _from_dynamic_kind(imp):
    if not imp or imp["kind"] != "from" or imp["level"] != 0:
        return ""
    return "import_module" if (imp["module"] == "importlib" and imp["name"] == "import_module") else (imp["name"] if imp["module"] == "builtins" and imp["name"] in DYNAMIC_BUILTINS else "")


def _collect_target_names(tgt, out):
    if isinstance(tgt, ast.Name):
        out.add(tgt.id)
    elif isinstance(tgt, ast.Starred):
        _collect_target_names(tgt.value, out)
    elif isinstance(tgt, (ast.Tuple, ast.List)):
        for e in tgt.elts:
            _collect_target_names(e, out)


def _collect_pattern_names(pattern):
    return [n.name if hasattr(n, "name") and n.name else n.rest for n in ast.walk(pattern) if (MATCH_NAME_NODES and isinstance(n, MATCH_NAME_NODES) and n.name) or (MATCH_MAP_NODE is not None and isinstance(n, MATCH_MAP_NODE) and n.rest)]


def _all_args(args):
    return args.posonlyargs + args.args + args.kwonlyargs + [a for a in (args.vararg, args.kwarg) if a is not None]


def _expand_type_parts(t, rest, call_suf):
    if not t or (not rest and not call_suf):
        return t or "?"
    out = ""
    for part in t.split("|"):
        if not part or part == "?" or part in BUILTIN_TYPES:
            out = merge_type_str(out, "?")
        else:
            sep = ":" if (part.startswith("$c:") and ":" not in part[3:]) else "."
            out = merge_type_str(out, ("%s%s%s%s" % (part, sep, ".".join(rest), call_suf)) if rest else (part + call_suf))
    return out or "?"


class BodyScanner(ast.NodeVisitor):
    def __init__(self, ctx, st_chain, class_name="", self_param="", initial_params=(), mod_bindings=None, mod_types=None, mod_vals=None, is_module=False, stmt_hook=None):
        self.ctx, self.st_chain, self.is_module, self.stmt_hook = ctx, list(st_chain), is_module, stmt_hook
        self.mod_bindings = ctx["mod_bindings"] if mod_bindings is None else mod_bindings
        self.mod_types, self.mod_vals = ctx["mod_types"] if mod_types is None else mod_types, ctx["mod_vals"] if mod_vals is None else mod_vals
        self.class_name, self.self_param, self.branch_depth = class_name, self_param, 0
        self.calls, self.refs, self.dynamics, self.local_imports = [], [], [], []
        self._binding_scopes = [{p: frozenset({("lvar",)}) for p in initial_params}]
        self._type_scopes, self._val_scopes = [{p: "?" for p in initial_params if p != self_param}], [{p: "?" for p in initial_params if p != self_param}]
        self._unmodified_params = {p for p in initial_params if p != self_param}
        self.var_types, self.var_vals, self.self_attr_types, self.self_attr_vals, self.strings, self._str_seen = {}, {}, {}, {}, [], set()
        self.inferred_returns, self._comp_vars = [], []

    def _in_module_top(self):
        return self.is_module and len(self._binding_scopes) == 1

    def _sync_top(self):
        if len(self._type_scopes) == 1:
            self.var_types, self.var_vals = dict(self._type_scopes[0]), dict(self._val_scopes[0])

    def snapshot_state(self):
        return dict(self._binding_scopes[-1]), dict(self._type_scopes[-1]), dict(self._val_scopes[-1])

    def _restore_state(self, state):
        self._binding_scopes[-1], self._type_scopes[-1], self._val_scopes[-1] = dict(state[0]), dict(state[1]), dict(state[2])
        self._sync_top()

    def bind_mod(self, name, texpr="", vexpr=None, decl=True):
        if decl:
            self._binding_scopes[0][name] = frozenset({("mod", name)})
        for scope, val in ((self._type_scopes[0], texpr or ("" if decl else None)), (self._val_scopes[0], vexpr if vexpr is not None else ("" if decl else None))):
            if val is not None:
                self._set_opt(scope, name, val)
        self._sync_top()

    def _set_opt(self, scope, name, val):
        if val:
            scope[name] = val
        else:
            scope.pop(name, None)

    def bind_class_nested(self, name, qual):
        self._binding_scopes[-1][name] = frozenset({("cls", qual)})
        for s in (self._type_scopes[-1], self._val_scopes[-1]):
            s.pop(name, None)

    def site(self, node):
        key = "%s:%d:%d" % (self.ctx["rel"], getattr(node, "lineno", 0), getattr(node, "col_offset", 0) + 1)
        n = self.ctx["sites"].get(key, 0)
        self.ctx["sites"][key] = n + 1
        return key if n == 0 else "%s#%d" % (key, n)

    def resolve_bindings(self, name):
        if any(name in s for s in self._comp_vars):
            return frozenset({("lvar",)})
        if not self.is_module and symbol_scope(name, self.st_chain) == "global":
            frame = self._binding_scopes[len(self._binding_scopes) - 1 - len(self._comp_vars)]
            return frame[name] if name in frame else self.mod_bindings.get(name, frozenset())
        return next((m[name] for m in reversed(self._binding_scopes) if name in m), frozenset() if self.is_module else frozenset({("lvar",)}))

    def set_var_type(self, name, texpr, vexpr=None):
        self._type_scopes[-1][name] = texpr or "?"
        if vexpr is not None:
            self._set_opt(self._val_scopes[-1], name, vexpr)
        if len(self._type_scopes) == 1:
            self._unmodified_params.discard(name)
        self._sync_top()

    def _lookup_scope(self, scopes, name):
        if any(name in s for s in self._comp_vars):
            return "?"
        if not self.is_module and symbol_scope(name, self.st_chain) == "global":
            return scopes[len(scopes) - 1 - len(self._comp_vars)].get(name, "")
        return next((m[name] for m in reversed(scopes) if name in m), "")

    def _bind_value_name(self, name, known_local=False):
        tag = ("mvar", name) if self._in_module_top() else (("lfn",) if known_local else ("lvar",))
        self._binding_scopes[-1][name] = frozenset({tag})

    def scan_stmts(self, stmts, skip_doc=False):
        for idx, stmt in enumerate(stmts):
            if not (skip_doc and idx == 0 and is_docstring(stmt)) and not (self.stmt_hook is not None and len(self._binding_scopes) == 1 and self.stmt_hook(stmt)):
                self.visit(stmt)

    def _scan_branch(self, stmts, base=None):
        if base is not None:
            self._restore_state(base)
        self.branch_depth += 1
        self.scan_stmts(stmts)
        self.branch_depth -= 1
        return self.snapshot_state()

    def visit_Global(self, node):
        for name in () if self._in_module_top() else node.names:
            if name not in self._binding_scopes[-1] and name in self.mod_bindings:
                self._binding_scopes[-1][name] = self.mod_bindings[name]

    def visit_Import(self, node):
        target, tag = (self.ctx["mod_imports"], "mimp") if self._in_module_top() else (self.local_imports, "limp")
        for imp in collect_imports(node):
            idx = len(target)
            target.append(imp)
            if imp["name"] != "*":
                alias = imp["alias"]
                self._binding_scopes[-1][alias] = frozenset({(tag, idx)})
                for s in (self._type_scopes[-1], self._val_scopes[-1]):
                    s.pop(alias, None)
                if len(self._type_scopes) == 1:
                    self._unmodified_params.discard(alias)
                self._sync_top()

    visit_ImportFrom = visit_Import

    def visit_If(self, node):
        if is_type_checking(node.test):
            return self.scan_stmts(node.orelse)
        self.visit(node.test)
        pre = self.snapshot_state()
        self._restore_state(merge_states((self._scan_branch(node.body, pre), self._scan_branch(node.orelse, pre))))

    def _visit_loop(self, node):
        is_for = isinstance(node, (ast.For, ast.AsyncFor))
        self.visit(node.iter if is_for else node.test)
        pre = self.snapshot_state()
        if is_for:
            self._mark_unknown_targets(node.target)
            self._visit_target_exprs(node.target)
        body_s = self._scan_branch(node.body)
        end_s = self._scan_branch(node.orelse, merge_states((pre, body_s)))
        self._restore_state(merge_states((pre, body_s, end_s)))

    visit_While = visit_For = visit_AsyncFor = _visit_loop

    def visit_Try(self, node):
        pre = self.snapshot_state()
        after_body = self._scan_branch(node.body, pre)
        handler_base, outcomes = merge_states((pre, after_body)), []
        for h in node.handlers:
            self._restore_state(handler_base)
            if h.type is not None:
                self.visit(h.type)
            if h.name:
                self._mark_unknown_targets(ast.Name(id=h.name))
            outcomes.append(self._scan_branch(h.body))
        outcomes.append(self._scan_branch(node.orelse, after_body))
        self._restore_state(merge_states(outcomes))
        self._scan_branch(node.finalbody)

    visit_TryStar = visit_Try

    def visit_Match(self, node):
        self.visit(node.subject)
        pre, outcomes, exhaustive = self.snapshot_state(), [], False
        for case in node.cases:
            self._restore_state(pre)
            for name in _collect_pattern_names(case.pattern):
                self._mark_unknown_targets(ast.Name(id=name))
            if case.guard is not None:
                self.visit(case.guard)
            outcomes.append(self._scan_branch(case.body))
            exhaustive = exhaustive or (case.guard is None and MATCH_AS_NODE is not None and isinstance(case.pattern, MATCH_AS_NODE) and case.pattern.pattern is None)
        if not exhaustive:
            outcomes.append(pre)
        self._restore_state(merge_states(outcomes))

    def visit_With(self, node):
        for item in node.items:
            self.visit(item.context_expr)
            if item.optional_vars is not None:
                self._mark_unknown_targets(item.optional_vars)
                self._visit_target_exprs(item.optional_vars)
        self._scan_branch(node.body)

    visit_AsyncWith = visit_With

    def _visit_nested(self, node):
        kind = "class" if isinstance(node, ast.ClassDef) else "function"
        extras = list(node.bases) + [kw.value for kw in node.keywords] if kind == "class" else list(node.args.defaults) + [x for x in node.args.kw_defaults if x is not None]
        for expr in list(node.decorator_list) + extras:
            self.visit(expr)
        self._bind_value_name(node.name, known_local=True)
        self._type_scopes[-1].pop(node.name, None)
        self._val_scopes[-1].pop(node.name, None)
        cst = child_symtable(self.st_chain[-1] if self.st_chain else None, node.name, node.lineno, kind)
        args = _all_args(node.args) if kind == "function" else ()
        self._push_scope({a.arg: (expr_type_name(a.annotation) or "?") for a in args}, cst)
        self.scan_stmts(node.body, skip_doc=True)
        self._pop_scope(cst)

    visit_FunctionDef = visit_AsyncFunctionDef = visit_ClassDef = _visit_nested

    def _push_scope(self, type_map, cst=None, comp_names=None):
        self._binding_scopes.append({k: frozenset({("lvar",)}) for k in type_map})
        self._type_scopes.append(type_map)
        self._val_scopes.append({k: "?" for k, v in type_map.items() if not v or v == "?"})
        if cst is not None:
            self.st_chain.append(cst)
        if comp_names is not None:
            self._comp_vars.append(comp_names)

    def _pop_scope(self, cst=None, has_comp=False):
        if has_comp:
            self._comp_vars.pop()
        if cst is not None:
            self.st_chain.pop()
        for s in (self._val_scopes, self._type_scopes, self._binding_scopes):
            s.pop()

    def _visit_assign_like(self, node):
        targets = node.targets if isinstance(node, ast.Assign) else [node.target]
        tname = expr_type_name(node.annotation) if isinstance(node, ast.AnnAssign) else ""
        if node.value is not None:
            self.visit(node.value)
        vinf = self.infer_type(node.value) if node.value is not None else ""
        is_none = isinstance(node.value, ast.Constant) and node.value.value is None
        vstate = None if node.value is None else ("" if is_none else (vinf or "?"))
        for tgt in targets:
            self._visit_target_exprs(tgt)
            self._record_target_type(tgt, tname or vinf, isinstance(node.value, ast.Lambda), node.value, is_none, vstate)

    visit_Assign = visit_AnnAssign = visit_NamedExpr = _visit_assign_like

    def visit_AugAssign(self, node):
        self.visit(node.value)
        self._visit_target_exprs(node.target)
        if isinstance(node.target, ast.Name):
            self._mark_unknown_targets(node.target)

    def _record_target_type(self, tgt, inferred, known_local, val, is_none, vstate=None):
        has_value = val is not None
        if isinstance(tgt, ast.Name):
            if inferred or has_value:
                self.set_var_type(tgt.id, inferred, vstate)
            if has_value:
                self._bind_value_name(tgt.id, known_local=known_local)
            return
        if isinstance(tgt, ast.Attribute):
            self._record_self_attr(tgt, inferred, has_value, is_none, vstate)
        elif has_value and isinstance(tgt, (ast.Tuple, ast.List)) and not self._bind_unpack(tgt, val):
            self._mark_unknown_targets(tgt)

    def _record_self_attr(self, tgt, inferred, has_value, is_none, vstate):
        if self.self_param and isinstance(tgt.value, ast.Name) and tgt.value.id == self.self_param:
            if sval := (inferred or ("?" if (has_value and not is_none) else "")):
                self.self_attr_types[tgt.attr] = merge_type_str(self.self_attr_types.get(tgt.attr, ""), sval)
            if vstate:
                self.self_attr_vals[tgt.attr] = merge_type_str(self.self_attr_vals.get(tgt.attr, ""), vstate)

    def _bind_unpack(self, tgt, val):
        if not isinstance(val, (ast.Tuple, ast.List)) or len(tgt.elts) != len(val.elts) or any(isinstance(e, ast.Starred) for e in (*tgt.elts, *val.elts)):
            return False
        for te, ve in zip(tgt.elts, val.elts):
            vinf, is_none = self.infer_type(ve), isinstance(ve, ast.Constant) and ve.value is None
            self._record_target_type(te, vinf, isinstance(ve, ast.Lambda), ve, is_none, "" if is_none else (vinf or "?"))
        return True

    def _mark_unknown_targets(self, tgt):
        names = set()
        _collect_target_names(tgt, names)
        for name in names:
            self.set_var_type(name, "?", "?")
            self._bind_value_name(name)

    def _visit_target_exprs(self, tgt):
        if isinstance(tgt, ast.Attribute):
            self.visit(tgt.value)
        elif isinstance(tgt, ast.Subscript):
            self.visit(tgt.value)
            self.visit(tgt.slice)
        elif isinstance(tgt, (ast.Tuple, ast.List)):
            for e in tgt.elts:
                self._visit_target_exprs(e)

    def visit_Return(self, node):
        if node.value is not None:
            self._record_return(node.value)
            self.visit(node.value)

    visit_Yield = visit_Return

    def visit_Constant(self, node):
        if isinstance(node.value, str) and node.value and len(node.value) <= 256 and "\n" not in node.value and node.value.strip() and node.value not in self._str_seen:
            self._str_seen.add(node.value)
            self.strings.append(node.value)

    def visit_Lambda(self, node):
        for d in node.args.defaults + [x for x in node.args.kw_defaults if x is not None]:
            self.visit(d)
        names = {a.arg for a in _all_args(node.args)}
        self._push_scope({p: "?" for p in names}, comp_names=names)
        self.visit(node.body)
        self._pop_scope(has_comp=True)

    def _visit_comp(self, comp):
        for gen in comp.generators:
            self.visit(gen.iter)
            gvars = set()
            _collect_target_names(gen.target, gvars)
            self._push_scope({p: "?" for p in gvars}, comp_names=gvars)
            for cond in gen.ifs:
                self.visit(cond)
        for part in ((comp.key, comp.value) if isinstance(comp, ast.DictComp) else (comp.elt,)):
            self.visit(part)
        for _ in comp.generators:
            self._pop_scope(has_comp=True)

    visit_ListComp = visit_SetComp = visit_GeneratorExp = visit_DictComp = _visit_comp

    def _emit_ref(self, kind, chain, base, node):
        bset = self.resolve_bindings(base)
        ext = frozenset(b for b in bset if b[0] not in ("lvar", "lfn"))
        if ext or (not bset and base not in BUILTIN_NAMES):
            self.refs.append({"kind": kind, "chain": chain, "site": self.site(node), **({"bindings": encode_bindings(ext)} if ext else {})})
            return True
        return False

    def visit_Name(self, node):
        if not isinstance(node.ctx, ast.Store):
            self._emit_ref("name", [node.id], node.id, node)

    def visit_Attribute(self, node):
        if chain := attr_chain(node):
            base = chain[0]
            if base == self.self_param or any(base in s for s in self._comp_vars) or self._emit_ref("attr", chain, base, node):
                return
        self.visit(node.value)

    def visit_Call(self, node):
        for expr in (*node.args, *(kw.value for kw in node.keywords)):
            self.visit(expr)
        if not self._check_dynamic(node):
            if isinstance(node.func, ast.Name):
                self._scan_name_call(node.func, node)
            elif isinstance(node.func, ast.Attribute):
                self._scan_attr_call(node.func, node)
            else:
                self.visit(node.func)

    def resolve_base_expr(self, node):
        while isinstance(node, ast.Subscript):
            node = node.value
        if chain := attr_chain(node):
            return self._infer_chain_type(chain, "") or ".".join(chain)
        return self.infer_type(node) if isinstance(node, ast.Call) else expr_type_name(node)

    def infer_type(self, val):
        if isinstance(val, ast.Call):
            return self._infer_call_type(val)
        if isinstance(val, ast.IfExp):
            return merge_type_str(self.infer_type(val.body) or "?", self.infer_type(val.orelse) or "?")
        if chain := attr_chain(val):
            return self._infer_chain_type(chain, "")
        if isinstance(val, ast.Constant):
            return "" if val.value is None else type(val.value).__name__
        return LIT_TYPE_NAMES.get(type(val), "")

    def _infer_call_type(self, val):
        dyn_kinds, _ = self._classify_dynamic_fn(val.func)
        if ("import_module" in dyn_kinds or "__import__" in dyn_kinds) and val.args and isinstance(val.args[0], ast.Constant) and isinstance(val.args[0].value, str):
            return "__module__:" + val.args[0].value
        chain = attr_chain(val.func)
        return self._infer_chain_type(chain, "()") if chain else ""

    def _infer_chain_type(self, chain, call_suf):
        head, rest = chain[0], chain[1:]
        if self.self_param and head == self.self_param and self.class_name:
            return ("$c:%s:%s%s" % (self.class_name, ".".join(rest), call_suf)) if rest else ("?" if call_suf else "$c:%s" % self.class_name)
        bset = self.resolve_bindings(head)
        if not bset:
            return head if (call_suf and not rest and head in BUILTIN_TYPES) else ""
        return self._encode_bound_chain(head, bset, rest, call_suf)

    def _live_mod_var(self, name, prefer_val=False):
        if self._in_module_top():
            return (self._lookup_scope(self._val_scopes, name) or self._lookup_scope(self._type_scopes, name)) if prefer_val else self._lookup_scope(self._type_scopes, name)
        if prefer_val and self.mod_vals is not self.ctx["mod_vals"] and (v := self.mod_vals.get(name, "")):
            return v
        return self.mod_types.get(name, "") if self.mod_types is not self.ctx["mod_types"] else ""

    def _encode_bound_chain(self, head, bset, rest, call_suf):
        out = ""
        for b in sorted(bset):
            if b[0] in ("lvar", "lfn"):
                part = _expand_type_parts(self._local_chain_src(head, b[0], rest, call_suf), rest, call_suf)
            elif b[0] in ("mod", "mvar") and (lt := self._live_mod_var(b[1], prefer_val=True)):
                part = _expand_type_parts(lt, rest, call_suf)
            else:
                part = _expand_type_parts(BINDING_PREFIX[b[0]] % b[1], rest, call_suf)
            out = merge_type_str(out, part)
        return out

    def _local_chain_src(self, head, bkind, rest, call_suf):
        v = self._lookup_scope(self._val_scopes, head)
        if call_suf and not rest:
            return "" if (bkind == "lfn" or not v or v.endswith("()")) else v
        return v or self._lookup_scope(self._type_scopes, head)

    def _record_return(self, val):
        t = self.infer_type(val) or "?"
        if t not in BUILTIN_TYPES and not t.startswith("__module__:"):
            self.inferred_returns.extend(p for p in t.split("|") if p and p not in self.inferred_returns)

    def _classify_dynamic_fn(self, fn):
        chain = attr_chain(fn)
        if not chain or len(chain) > 2:
            return set(), True
        bset = self.resolve_bindings(chain[0])
        if not bset:
            return ({chain[0]}, False) if (len(chain) == 1 and chain[0] in DYNAMIC_BUILTINS) else (set(), True)
        dks = [self._binding_dynamic_kind(b, chain) for b in bset]
        return {dk for dk in dks if dk}, any(not dk for dk in dks)

    def _binding_dynamic_kind(self, b, chain):
        if b[0] not in ("mimp", "limp"):
            return ""
        arr = self.ctx["mod_imports"] if b[0] == "mimp" else self.local_imports
        imp = arr[b[1]] if 0 <= b[1] < len(arr) else None
        return _attr_dynamic_kind(imp, chain[1]) if len(chain) == 2 else _from_dynamic_kind(imp)

    def _check_dynamic(self, call):
        site, fn = self.site(call), call.func
        if isinstance(fn, ast.Subscript) and isinstance(fn.value, ast.Call) and (done := self._check_subscript_dynamic(fn, site)):
            return done == "stop"
        kinds, has_other = self._classify_dynamic_fn(fn)
        if "getattr" in kinds and len(call.args) >= 2:
            if isinstance(call.args[1], ast.Constant) and isinstance(call.args[1].value, str):
                self._emit_receiver_call(call.args[0], call.args[1].value, site, scan_inner=False)
            else:
                self._append_dyn_recv("getattr", site, call.args[0])
            return not has_other
        if ("import_module" in kinds or "__import__" in kinds) and call.args:
            arg0 = call.args[0]
            if isinstance(arg0, ast.Constant) and isinstance(arg0.value, str):
                self.calls.append({"kind": "import_module_const", "name": arg0.value, "site": site})
            else:
                self.dynamics.append({"kind": "import_module", "site": site, "prefix": static_prefix(arg0).rstrip(".")})
            return not has_other
        return False

    def _append_dyn_recv(self, kind, site, obj):
        rec = {"kind": kind, "site": site, "receiver": "", "receiver_kind": ""}
        if obj is not None:
            rec.update(self._describe_receiver(obj))
        self.dynamics.append(rec)

    def _check_subscript_dynamic(self, fn, site):
        kinds, has_other = self._classify_dynamic_fn(fn.value.func)
        if not (hit := kinds & {"globals", "locals", "vars"}):
            return ""
        dyn_kind = sorted(hit)[0]
        self._append_dyn_recv(dyn_kind, site, fn.value.args[0] if dyn_kind == "vars" and fn.value.args else None)
        self.visit(fn.slice)
        return "cont" if has_other else "stop"

    def _describe_receiver(self, obj):
        if isinstance(obj, ast.Name):
            rk, rn, rbinds = self._describe_name_receiver(obj.id)
            return {"receiver_kind": rk, "receiver": rn, **({"bindings": rbinds} if rbinds else {})}
        if isinstance(obj, ast.Call) and (t := self.infer_type(obj)) and "?" not in t.split("|") and t not in BUILTIN_TYPES:
            return {"receiver_kind": "type", "receiver": t}
        kind, steps, bindings, local_flag, builtin_flag, rec_type = self._extract_steps(obj)
        if kind != "steps" or builtin_flag:
            return {"receiver_kind": "unknown"}
        rec = {"receiver_kind": "steps", "steps": steps, "receiver_local": local_flag}
        rec.update({k: v for k, v in (("bindings", bindings), ("receiver_type", rec_type)) if v})
        return rec

    def _describe_name_receiver(self, name):
        if self.self_param and name == self.self_param:
            return "self", self.class_name, []
        if not (bset := self.resolve_bindings(name)):
            return "unknown", "", []
        return self._describe_local_receiver(name, bset) if any(b[0] in ("lvar", "lfn") for b in bset) else ("bindings", "", encode_bindings(bset))

    def _eff_local_type(self, name):
        t, v = self._lookup_scope(self._type_scopes, name), self._lookup_scope(self._val_scopes, name)
        return v if (v and (not t or t == "?" or t in BUILTIN_TYPES)) else t

    def _describe_local_receiver(self, name, bset):
        t = self._eff_local_type(name)
        if all(b[0] in ("lvar", "lfn") for b in bset) and (not t or (t == "?" and len(self._type_scopes) == 1 and name in self._unmodified_params)):
            return "local", name, []
        if not t or "?" in t.split("|"):
            return "unknown", "", []
        return "type", merge_type_str(t, "|".join(BINDING_PREFIX[b[0]] % b[1] for b in sorted(bset) if b[0] not in ("lvar", "lfn"))), []

    def _scan_name_call(self, fn, call):
        name, site, bset = fn.id, self.site(call), self.resolve_bindings(fn.id)
        if (not bset and name not in BUILTIN_NAMES) or (bset and bset != frozenset({("lfn",)})):
            self.calls.append({"kind": "name", "name": name, "site": site, **({"bindings": encode_bindings(bset)} if bset else {})})

    def _scan_attr_call(self, fn, call):
        site = self.site(call)
        if isinstance(fn.value, ast.Call) and isinstance(fn.value.func, ast.Name) and fn.value.func.id == "super":
            self.calls.append({"kind": "super", "name": fn.attr, "site": site})
        else:
            self._emit_receiver_call(fn.value, fn.attr, site, scan_inner=True)

    def _emit_receiver_call(self, obj, attr, site, scan_inner):
        kind, steps, bindings, local_flag, builtin_flag, rec_type = self._extract_steps(obj)
        if kind == "self":
            self.calls.append({"kind": "self", "name": attr, "site": site})
        elif kind == "steps":
            if scan_inner:
                self._visit_first_call(obj)
            rec = {"kind": "attr", "steps": steps, "name": attr, "receiver_local": local_flag, "receiver_builtin": builtin_flag, "site": site}
            rec.update({k: v for k, v in (("bindings", bindings), ("receiver_type", rec_type)) if v})
            self.calls.append(rec)
        else:
            if scan_inner:
                self.visit(obj)
            if kind != "literal":
                self.calls.append({"kind": "unknown_attr", "name": attr, "site": site})

    def _visit_first_call(self, node):
        while isinstance(node, ast.Attribute):
            node = node.value
        if isinstance(node, ast.Call):
            self.visit_Call(node)

    def _extract_steps(self, node):
        if isinstance(node, LITERAL_TYPES):
            return "literal", [], [], False, True, ""
        if isinstance(node, ast.Name) and self.self_param and node.id == self.self_param:
            return "self", [], [], False, False, ""
        steps, cur = [], node
        while True:
            is_call = isinstance(cur, ast.Call)
            cur = cur.func if is_call else cur
            if isinstance(cur, ast.Attribute):
                steps.append({"n": cur.attr, "c": is_call})
                cur = cur.value
                continue
            return self._finish_steps(cur.id, is_call, steps) if isinstance(cur, ast.Name) else ("unknown", [], [], False, False, "")

    def _finish_steps(self, name, is_call, steps):
        if self.self_param and name == self.self_param and not is_call:
            steps.append({"n": "$self", "c": False})
            return "steps", steps[::-1], [], False, False, ""
        steps.append({"n": name, "c": is_call})
        bset = self.resolve_bindings(name)
        only_local = bool(bset) and all(b[0] in ("lvar", "lfn") for b in bset)
        rec_type = "" if is_call else self._step_receiver_type(name, bset)
        builtin_flag = (not bset and name in BUILTIN_NAMES) or (only_local and rec_type in BUILTIN_TYPES)
        return "steps", steps[::-1], encode_bindings(bset), only_local, builtin_flag, rec_type

    def _step_receiver_type(self, name, bset):
        if any(b[0] in ("lvar", "lfn") for b in bset):
            t = self._eff_local_type(name)
            return "" if (t == "?" and len(self._type_scopes) == 1 and name in self._unmodified_params) else t
        if bset in (frozenset({("mod", name)}), frozenset({("mvar", name)})):
            return self._live_mod_var(name, prefer_val=True)
        return ""
