import sys

if sys.version_info[0] < 3:
    sys.exit(9009)

import ast
import hashlib
import importlib.util
import io
import json
import os
import symtable
import tokenize

SCAN = None
TYPE_ALIAS_NODE = getattr(ast, "TypeAlias", None)


def sha256_text(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def dump_node(node):
    return ast.dump(node, include_attributes=False)


def hash_json(obj):
    return sha256_text(json.dumps(obj, sort_keys=True))


def as_list(val):
    return [] if val is None else (val if isinstance(val, list) else [val])


def is_main_guard(node):
    if not isinstance(node, ast.If) or not isinstance(node.test, ast.Compare):
        return False
    t = node.test
    if len(t.ops) != 1 or len(t.comparators) != 1 or not isinstance(t.ops[0], ast.Eq):
        return False
    pair = (t.left, t.comparators[0])
    return any(isinstance(a, ast.Name) and a.id == "__name__" and isinstance(b, ast.Constant) and b.value == "__main__" for a, b in (pair, pair[::-1]))


def is_pure_const(node):
    if isinstance(node, ast.Constant):
        return True
    if isinstance(node, (ast.Tuple, ast.List, ast.Set)):
        return all(is_pure_const(e) for e in node.elts)
    if isinstance(node, ast.Dict):
        return all((k is None or is_pure_const(k)) and is_pure_const(v) for k, v in zip(node.keys, node.values))
    if isinstance(node, ast.UnaryOp):
        return is_pure_const(node.operand)
    return isinstance(node, ast.BinOp) and is_pure_const(node.left) and is_pure_const(node.right)


def load_scanner(scan_path):
    global SCAN
    if SCAN is not None:
        return SCAN
    target = scan_path or os.path.join(os.path.dirname(os.path.abspath(__file__)), "py_scan.py")
    spec = importlib.util.spec_from_file_location("_theora_py_scan", target)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    SCAN = mod
    return mod


class _AnnotationStripper(ast.NodeTransformer):
    def visit_arg(self, node):
        return ast.arg(arg=node.arg, annotation=None, type_comment=None)

    def visit_AnnAssign(self, node):
        return None if node.value is None else ast.Assign(targets=[self.visit(node.target)], value=self.visit(node.value))

    def visit_If(self, node):
        if SCAN.is_type_checking(node.test):
            return [s for item in node.orelse for s in as_list(self.visit(item))]
        return self.generic_visit(node)

    def _strip_fn(self, node):
        clone = self.generic_visit(ast.copy_location(type(node)(**{k: v for k, v in ast.iter_fields(node)}), node))
        clone.returns, clone.type_comment = None, None
        if hasattr(clone, "type_params"):
            clone.type_params = []
        return clone

    visit_FunctionDef = _strip_fn
    visit_AsyncFunctionDef = _strip_fn

    def visit_ClassDef(self, node):
        clone = self.generic_visit(ast.copy_location(ast.ClassDef(**{k: v for k, v in ast.iter_fields(node)}), node))
        if hasattr(clone, "type_params"):
            clone.type_params = []
        return clone

    def generic_visit(self, node):
        if TYPE_ALIAS_NODE is not None and isinstance(node, TYPE_ALIAS_NODE):
            return None
        return type(node)(**{name: self._strip_field(name, val) for name, val in ast.iter_fields(node)})

    def _strip_field(self, name, val):
        if name == "type_comment":
            return None
        if isinstance(val, list):
            return [s for item in val for s in as_list(self.visit(item) if isinstance(item, ast.AST) else item)]
        return self.visit(val) if isinstance(val, ast.AST) else val


class _InitBodyStripper(_AnnotationStripper):
    def _strip_fn(self, node):
        clone = super()._strip_fn(node)
        clone.body = [ast.Pass()]
        return clone

    visit_FunctionDef = _strip_fn
    visit_AsyncFunctionDef = _strip_fn

    def visit_ClassDef(self, node):
        clone = super().visit_ClassDef(node)
        if clone.body and SCAN.is_docstring(clone.body[0]):
            clone.body = clone.body[1:]
        return clone


def strip_annotations(node):
    return _AnnotationStripper().visit(node)


def strip_init_stmt(node):
    return _InitBodyStripper().visit(node)


def func_hashes(node, type_only):
    sig = hash_json({
        "async": isinstance(node, ast.AsyncFunctionDef), "name": node.name,
        "args": dump_node(node.args), "returns": dump_node(node.returns) if node.returns else "",
        "decorators": _dump_nodes(node.decorator_list), "type_params": _dump_nodes(getattr(node, "type_params", ())),
    })
    if type_only:
        return "", sig
    body = node.body[1:] if node.body and SCAN.is_docstring(node.body[0]) else node.body
    clone = strip_annotations(type(node)(name=node.name, args=node.args, body=body, decorator_list=node.decorator_list, returns=None))
    return sha256_text(dump_node(clone)), sig


def func_def_exec_items(stmt):
    dumps, exprs = [], []
    for dec in stmt.decorator_list:
        dumps.append("dec:" + stmt.name + ":" + dump_node(strip_annotations(dec)))
        exprs.append(dec)
    for d in list(stmt.args.defaults) + [x for x in stmt.args.kw_defaults if x is not None]:
        if not is_pure_const(d):
            dumps.append("def:" + stmt.name + ":" + dump_node(strip_annotations(d)))
            exprs.append(d)
    return dumps, exprs


def class_hashes(node, type_only):
    sig_stmts, body_stmts = _collect_class_body_dumps(node.body)
    sig = hash_json({
        "name": node.name, "bases": _dump_nodes(node.bases), "keywords": _dump_nodes(node.keywords),
        "decorators": _dump_nodes(node.decorator_list), "type_params": _dump_nodes(getattr(node, "type_params", ())),
        "stmts": sig_stmts,
    })
    if type_only:
        return "", sig, False
    has_exec = bool(node.bases or node.keywords or node.decorator_list or body_stmts)
    body = hash_json({
        "name": node.name, "bases": _dump_stripped(node.bases), "keywords": _dump_stripped(node.keywords),
        "decorators": _dump_stripped(node.decorator_list), "stmts": body_stmts,
    })
    return body, sig, has_exec


def _dump_nodes(nodes):
    return [dump_node(n) for n in nodes]


def _dump_stripped(nodes):
    return [dump_node(strip_annotations(n)) for n in nodes]


def _collect_class_body_dumps(stmts):
    sig_stmts, body_stmts = [], []
    for idx, stmt in enumerate(stmts):
        if idx == 0 and SCAN.is_docstring(stmt):
            continue
        _collect_one_class_dump(stmt, sig_stmts, body_stmts)
    return sig_stmts, body_stmts


def _collect_one_class_dump(stmt, sig_stmts, body_stmts):
    if isinstance(stmt, (ast.FunctionDef, ast.AsyncFunctionDef)):
        body_stmts.extend(func_def_exec_items(stmt)[0])
    elif isinstance(stmt, ast.ClassDef):
        nb, _, nexec = class_hashes(stmt, False)
        if nexec:
            body_stmts.append("cls:" + stmt.name + ":" + nb)
    else:
        sig_stmts.append(dump_node(stmt))
        body_stmts.extend(dump_node(item) for item in as_list(strip_init_stmt(stmt)))


def extract_comments(raw):
    comments = []
    try:
        for tok in tokenize.tokenize(io.BytesIO(raw).readline):
            if tok.type == tokenize.COMMENT:
                comments.append((tok.start[0], tok.string))
    except (tokenize.TokenError, IndentationError, SyntaxError, UnicodeDecodeError):
        pass
    return comments


def assign_comments(comments, decl_ranges):
    by_decl, init_comments, leading = {}, [], {}
    comment_lines = {ln for ln, _ in comments}
    for start_ln, _, did in decl_ranges:
        cur = start_ln - 1
        while cur >= 1 and cur in comment_lines and cur not in leading:
            leading[cur] = did
            cur -= 1
    ordered = sorted(decl_ranges, key=lambda r: (r[1] - r[0], r[0]))
    for ln, text in comments:
        owner = leading.get(ln) or next((did for s, e, did in ordered if s <= ln <= e), None)
        if owner is not None:
            by_decl.setdefault(owner, []).append(text)
        else:
            init_comments.append(text)
    return by_decl, init_comments


def parse_fixture_meta(decorators):
    is_fix, fix_name, autouse = False, "", False
    for dec in decorators:
        chain = SCAN.attr_chain(dec.func if isinstance(dec, ast.Call) else dec)
        if not chain or chain[-1] != "fixture" or (len(chain) > 1 and chain[-2] != "pytest"):
            continue
        is_fix = True
        if isinstance(dec, ast.Call):
            fix_name, autouse = _fixture_call_args(dec, fix_name, autouse)
    return is_fix, fix_name, autouse


def _fixture_call_args(dec, fix_name, autouse):
    for kw in dec.keywords:
        if kw.arg == "name" and isinstance(kw.value, ast.Constant) and isinstance(kw.value.value, str):
            fix_name = kw.value.value
        elif kw.arg == "autouse" and isinstance(kw.value, ast.Constant) and kw.value.value is True:
            autouse = True
    return fix_name, autouse


def extract_params(func_node):
    args = func_node.args
    params = [{"name": a.arg, "type_expr": SCAN.expr_type_name(a.annotation)} for a in args.posonlyargs + args.args + args.kwonlyargs]
    for extra in (args.vararg, args.kwarg):
        if extra:
            params.append({"name": extra.arg, "type_expr": SCAN.expr_type_name(extra.annotation), "is_vararg": True})
    return params


def decl_span(node):
    start = min([node.lineno] + [d.lineno for d in getattr(node, "decorator_list", ())])
    return start, getattr(node, "end_lineno", node.lineno)


def _func_identity(ctx, node, class_name, is_fix):
    rel = ctx["rel"]
    qual = "%s.%s" % (class_name, node.name) if class_name else node.name
    is_test = ctx["test_file"] and node.name.startswith("test_") and not is_fix and (not class_name or class_name.startswith("Test"))
    kind = "test" if is_test else ("method" if class_name else "func")
    tc = (("%s::%s" % (class_name, node.name)) if class_name else node.name) if is_test else ""
    return "%s#%s:%s" % (rel, kind, qual), kind, "pytest" if is_test else "", tc


def _decorator_names(node):
    return {chain[-1] for dec in node.decorator_list if (chain := SCAN.attr_chain(dec.func if isinstance(dec, ast.Call) else dec))}


def prepare_func(ctx, node, parent_st, class_name, type_only, live_state, owner_cls=None):
    decs = _decorator_names(node)
    is_fix, fix_name, autouse = parse_fixture_meta(node.decorator_list)
    params = extract_params(node)
    self_param = params[0]["name"] if class_name and "staticmethod" not in decs and params else ""
    did, kind, runner, tc = _func_identity(ctx, node, class_name, is_fix)
    def_scanner = _scan_func_header(ctx, node, parent_st, class_name, type_only, live_state)
    bhash, shash = func_hashes(node, type_only)
    rec = {
        "id": did, "file": ctx["rel"], "language": "python", "kind": kind, "name": node.name, "receiver": class_name,
        "body_hash": bhash, "sig_hash": shash, "runner": runner, "test_case": tc, "line": node.lineno,
        "params": params, "return_type": SCAN.expr_type_name(node.returns), "return_val": "",
        "is_fixture": is_fix, "fixture_name": fix_name or (node.name if is_fix else ""),
        "autouse": autouse, "is_static": "staticmethod" in decs, "is_classmethod": "classmethod" in decs,
        "local_imports": list(def_scanner.local_imports), "var_types": {}, "self_attr_types": {}, "self_attr_vals": {},
        "calls": list(def_scanner.calls), "refs": list(def_scanner.refs),
        "dynamics": list(def_scanner.dynamics), "strings": list(def_scanner.strings),
    }
    if not type_only:
        ctx["deferred_funcs"].append((node, rec, list(parent_st), class_name, self_param, params, owner_cls))
    return rec


def _scan_func_header(ctx, node, parent_st, class_name, type_only, live_state):
    scanner = SCAN.BodyScanner(ctx, list(parent_st), class_name, mod_bindings=live_state[0], mod_types=live_state[1], mod_vals=live_state[2])
    if not type_only:
        for expr in list(node.decorator_list) + list(node.args.defaults) + [x for x in node.args.kw_defaults if x is not None]:
            scanner.visit(expr)
    return scanner


def scan_deferred_func(ctx, item):
    node, rec, parent_st, class_name, self_param, params, owner_cls = item
    cst = SCAN.child_symtable(parent_st[-1] if parent_st else None, node.name, node.lineno, "function")
    scanner = SCAN.BodyScanner(ctx, parent_st + ([cst] if cst else []), class_name, self_param, [p["name"] for p in params])
    scanner.local_imports = list(rec["local_imports"])
    for p in params:
        if p["type_expr"] and p["name"] != self_param:
            scanner.set_var_type(p["name"], p["type_expr"], "")
    scanner.scan_stmts(node.body, skip_doc=True)
    rec["local_imports"], rec["var_types"] = scanner.local_imports, scanner.var_types
    rec["self_attr_types"], rec["self_attr_vals"] = scanner.self_attr_types, scanner.self_attr_vals
    rec["calls"].extend(scanner.calls)
    rec["refs"].extend(scanner.refs)
    rec["dynamics"].extend(scanner.dynamics)
    _extend_unique(rec["strings"], scanner.strings)
    rec["return_val"] = "|".join(scanner.inferred_returns)
    if owner_cls is not None:
        for key in ("self_attr_types", "self_attr_vals"):
            _merge_cls_attrs(owner_cls, key, rec[key], scanner.local_imports)


def _extend_unique(dst, extra):
    seen = set(dst)
    for s in extra:
        if s not in seen:
            seen.add(s)
            dst.append(s)


def _merge_cls_attrs(cls_rec, key, method_attrs, method_imports):
    attrs = cls_rec[key]
    cls_imports = cls_rec.setdefault("local_imports", [])
    for k, v in method_attrs.items():
        attrs[k] = SCAN.merge_type_str(attrs.get(k, ""), _remap_local_imports(v, method_imports, cls_imports))


def _remap_local_imports(texpr, src_imports, dst_imports):
    if "$li:" not in texpr or not src_imports:
        return texpr
    return "|".join(_remap_one_local_import(p, src_imports, dst_imports) for p in texpr.split("|"))


def _remap_one_local_import(part, src_imports, dst_imports):
    if not part.startswith("$li:"):
        return part
    num, sep, tail = part[4:].partition(".")
    call_suf = ""
    if not sep and num.endswith("()"):
        num, call_suf = num[:-2], "()"
    if not num.isdigit() or int(num) >= len(src_imports):
        return part
    new_idx = len(dst_imports)
    dst_imports.append(src_imports[int(num)])
    return "$li:%d%s%s%s" % (new_idx, sep, tail, call_suf)


def _merge_class_live(mod_state, cls_scanner):
    b, t, v = dict(mod_state[0]), dict(mod_state[1]), dict(mod_state[2])
    b.update(cls_scanner._binding_scopes[0])
    t.update(cls_scanner._type_scopes[0])
    v.update(cls_scanner._val_scopes[0])
    return b, t, v


def extract_class(ctx, node, parent_st, prefix, type_only, live_state, parent_imports=()):
    qual = "%s.%s" % (prefix, node.name) if prefix else node.name
    did = "%s#type:%s" % (ctx["rel"], qual)
    cst = SCAN.child_symtable(parent_st[-1] if parent_st else None, node.name, node.lineno, "class")
    st_chain = list(parent_st) + ([cst] if cst else [])
    cls_imports = []
    hdr = SCAN.BodyScanner(ctx, st_chain, qual, mod_bindings=live_state[0], mod_types=live_state[1], mod_vals=live_state[2])
    base_scan = SCAN.BodyScanner(ctx, list(parent_st), prefix, mod_bindings=live_state[0], mod_types=live_state[1], mod_vals=live_state[2], is_module=True)
    base_scan._binding_scopes[0], base_scan._type_scopes[0], base_scan._val_scopes[0] = dict(live_state[0]), dict(live_state[1]), dict(live_state[2])
    bases = [_remap_local_imports(bname, parent_imports, cls_imports) for b in node.bases if (bname := base_scan.resolve_base_expr(b))]
    if not type_only:
        for expr in list(node.bases) + [kw.value for kw in node.keywords] + list(node.decorator_list):
            hdr.visit(expr)
    bhash, shash, has_exec = class_hashes(node, type_only)
    cls_rec = {
        "id": did, "file": ctx["rel"], "language": "python", "kind": "type", "name": node.name, "receiver": prefix,
        "body_hash": bhash, "sig_hash": shash, "line": node.lineno, "bases": bases,
        "local_imports": cls_imports, "self_attr_types": {}, "self_attr_vals": {}, "calls": hdr.calls, "refs": hdr.refs,
        "dynamics": hdr.dynamics, "strings": hdr.strings, "has_side_effect": has_exec,
    }
    children = []
    _scan_class_body(ctx, node.body, st_chain, qual, type_only, hdr, cls_rec, children, live_state)
    ctx["decls"].append(cls_rec)
    ctx["ranges"].append((*decl_span(node), did))
    ctx["decls"].extend(children)
    return cls_rec


def _scan_class_body(ctx, stmts, st_chain, qual, type_only, scanner, cls_rec, children, live_state):
    def handle_stmt(stmt, cur_type_only=type_only):
        if isinstance(stmt, ast.If) and SCAN.is_type_checking(stmt.test):
            for s in stmt.body:
                handle_stmt(s, True)
            scanner.scan_stmts(stmt.orelse)
            return True
        if isinstance(stmt, (ast.FunctionDef, ast.AsyncFunctionDef)):
            _handle_class_method(ctx, stmt, st_chain, qual, cur_type_only, scanner, cls_rec, children, _merge_class_live(live_state, scanner))
            return True
        if isinstance(stmt, ast.ClassDef):
            nested = extract_class(ctx, stmt, st_chain, qual, cur_type_only, _merge_class_live(live_state, scanner), scanner.local_imports)
            if not cur_type_only:
                scanner.bind_class_nested(stmt.name, "%s.%s" % (qual, stmt.name))
                if nested["has_side_effect"]:
                    scanner.calls.extend(nested["calls"])
                    scanner.refs.extend(nested["refs"])
                    scanner.dynamics.extend(nested["dynamics"])
            return True
        if cur_type_only and isinstance(stmt, ast.AnnAssign) and isinstance(stmt.target, ast.Name):
            if tname := SCAN.expr_type_name(stmt.annotation):
                cls_rec["self_attr_types"][stmt.target.id] = SCAN.merge_type_str(cls_rec["self_attr_types"].get(stmt.target.id, ""), tname)
            return True
        return cur_type_only

    scanner.stmt_hook = handle_stmt
    scanner.scan_stmts(stmts, skip_doc=True)
    for dst_key, src_map in (("self_attr_types", scanner.var_types), ("self_attr_vals", scanner.var_vals)):
        for k, v in src_map.items():
            cls_rec[dst_key][k] = SCAN.merge_type_str(cls_rec[dst_key].get(k, ""), _remap_local_imports(v, scanner.local_imports, cls_rec["local_imports"]))


def _handle_class_method(ctx, stmt, st_chain, qual, type_only, scanner, cls_rec, children, live_state):
    mrec = prepare_func(ctx, stmt, st_chain, qual, type_only, live_state, owner_cls=cls_rec)
    children.append(mrec)
    ctx["ranges"].append((*decl_span(stmt), mrec["id"]))
    if not type_only:
        for expr in func_def_exec_items(stmt)[1]:
            scanner.visit(expr)


def extract_var(ctx, stmt, mod_st, type_only, init_scanner):
    parsed = _parse_var_stmt(stmt)
    if parsed is None:
        return None
    names, tname, val, raw_sig = parsed
    has_val = (not type_only) and val is not None
    live_state = init_scanner.snapshot_state()
    for vname in names:
        _record_one_var(ctx, stmt, mod_st, vname, tname, val, raw_sig, has_val, init_scanner, live_state)
    last = ctx["decls"][-1]
    return names, has_val, bool(last.get("has_side_effect")), last.get("body_hash", "")


def _record_one_var(ctx, stmt, mod_st, vname, tname, val, raw_sig, has_val, init_scanner, live_state):
    did = "%s#var:%s" % (ctx["rel"], vname)
    vs = SCAN.BodyScanner(ctx, [mod_st], mod_bindings=live_state[0], mod_types=live_state[1], mod_vals=live_state[2])
    if has_val:
        vs.visit(val)
    val_inferred = vs.infer_type(val) if has_val else ""
    inferred = tname or val_inferred
    is_none = has_val and isinstance(val, ast.Constant) and val.value is None
    if has_val:
        init_scanner.bind_mod(vname, inferred or ("" if is_none else "?"), "" if is_none else (val_inferred or "?"))
    elif tname:
        init_scanner.bind_mod(vname, tname, decl=False)
    ctx["decls"].append({
        "id": did, "file": ctx["rel"], "language": "python", "kind": "var", "name": vname,
        "body_hash": sha256_text(dump_node(strip_annotations(val))) if has_val else "",
        "sig_hash": sha256_text(raw_sig), "line": stmt.lineno,
        "has_side_effect": has_val and not is_pure_const(val),
        "var_types": {vname: inferred} if inferred else {}, "calls": vs.calls,
        "refs": vs.refs, "dynamics": vs.dynamics, "strings": vs.strings,
    })
    ctx["ranges"].append((stmt.lineno, getattr(stmt, "end_lineno", stmt.lineno), did))


def _parse_var_stmt(stmt):
    if isinstance(stmt, ast.Assign):
        names = [t.id for t in stmt.targets if isinstance(t, ast.Name)]
        return (names, "", stmt.value, dump_node(stmt.value)) if len(names) == len(stmt.targets) and names else None
    if isinstance(stmt, ast.AnnAssign) and isinstance(stmt.target, ast.Name):
        return [stmt.target.id], SCAN.expr_type_name(stmt.annotation), stmt.value, dump_node(stmt)
    return None


def _record_init_exec(init_state, token):
    init_state["parts"].append(token)
    init_state["active"] = True


def _record_init_bind(init_state, kind, names):
    init_state["parts"].append("bind:%s:%s" % (kind, ",".join(names)))
    for name in names:
        if name in init_state["binds"]:
            init_state["active"] = True
        init_state["binds"].add(name)


def walk_module(ctx, stmts, mod_st, init_scanner, init_state):
    def handle_stmt(stmt):
        at_root = init_scanner.branch_depth == 0
        if isinstance(stmt, (ast.Import, ast.ImportFrom)):
            if at_root:
                _record_init_exec(init_state, dump_node(stmt))
            return False
        if isinstance(stmt, ast.If) and SCAN.is_type_checking(stmt.test):
            _walk_type_only(ctx, stmt.body, mod_st, init_scanner)
            init_scanner.scan_stmts(stmt.orelse)
            return True
        if isinstance(stmt, (ast.FunctionDef, ast.AsyncFunctionDef)):
            _record_module_func(ctx, stmt, mod_st, False, init_scanner, init_state, at_root)
            return True
        if isinstance(stmt, ast.ClassDef):
            _record_module_class(ctx, stmt, mod_st, False, init_scanner, init_state, at_root)
            return True
        if TYPE_ALIAS_NODE is not None and isinstance(stmt, TYPE_ALIAS_NODE):
            _record_type_alias(ctx, stmt)
            return True
        return _handle_module_other(ctx, stmt, mod_st, init_scanner, init_state, at_root)

    init_scanner.stmt_hook = handle_stmt
    init_scanner.scan_stmts(stmts, skip_doc=True)


def _handle_module_other(ctx, stmt, mod_st, init_scanner, init_state, at_root):
    if at_root:
        var_info = extract_var(ctx, stmt, mod_st, False, init_scanner)
        if var_info is not None:
            names, has_val, has_side_effect, bhash = var_info
            if has_val:
                if has_side_effect:
                    _record_init_exec(init_state, "var:%s:%s" % (",".join(names), bhash))
                else:
                    _record_init_bind(init_state, "var", names)
            return True
    if at_root and is_main_guard(stmt):
        return True
    if at_root:
        _record_init_exec(init_state, dump_node(strip_init_stmt(stmt)))
    return False


def _walk_type_only(ctx, stmts, mod_st, init_scanner):
    for stmt in stmts:
        _walk_one_type_only(ctx, stmt, mod_st, init_scanner)


def _walk_one_type_only(ctx, stmt, mod_st, init_scanner):
    if isinstance(stmt, (ast.Import, ast.ImportFrom)):
        ctx["mod_imports"].extend(SCAN.collect_imports(stmt, type_only=True))
        return
    if isinstance(stmt, ast.If) and SCAN.is_type_checking(stmt.test):
        _walk_type_only(ctx, stmt.body + stmt.orelse, mod_st, init_scanner)
        return
    if isinstance(stmt, (ast.FunctionDef, ast.AsyncFunctionDef)):
        _record_module_func(ctx, stmt, mod_st, True, init_scanner, None, False)
        return
    if isinstance(stmt, ast.ClassDef):
        _record_module_class(ctx, stmt, mod_st, True, init_scanner, None, False)
        return
    if TYPE_ALIAS_NODE is not None and isinstance(stmt, TYPE_ALIAS_NODE):
        _record_type_alias(ctx, stmt)
        return
    extract_var(ctx, stmt, mod_st, True, init_scanner)


def _record_module_func(ctx, stmt, mod_st, type_only, init_scanner, init_state, at_root):
    frec = prepare_func(ctx, stmt, [mod_st], "", type_only, init_scanner.snapshot_state())
    ctx["decls"].append(frec)
    ctx["ranges"].append((*decl_span(stmt), frec["id"]))
    if type_only:
        return
    dumps, exprs = func_def_exec_items(stmt)
    if at_root:
        for d in dumps:
            _record_init_exec(init_state, d)
        _record_init_bind(init_state, "func", [stmt.name])
    for expr in exprs:
        init_scanner.visit(expr)
    init_scanner.bind_mod(stmt.name)


def _record_module_class(ctx, stmt, mod_st, type_only, init_scanner, init_state, at_root):
    cls_rec = extract_class(ctx, stmt, [mod_st], "", type_only, init_scanner.snapshot_state())
    if type_only:
        return
    init_scanner.bind_class_nested(stmt.name, stmt.name)
    if cls_rec["has_side_effect"]:
        if at_root:
            _record_init_exec(init_state, "cls:" + cls_rec["body_hash"])
        init_scanner.calls.extend(cls_rec["calls"])
        init_scanner.refs.extend(cls_rec["refs"])
        init_scanner.dynamics.extend(cls_rec["dynamics"])
    if at_root:
        _record_init_bind(init_state, "class", [stmt.name])


def _record_type_alias(ctx, stmt):
    if isinstance(stmt.name, ast.Name):
        did = "%s#type:%s" % (ctx["rel"], stmt.name.id)
        ctx["decls"].append({"id": did, "file": ctx["rel"], "language": "python", "kind": "type", "name": stmt.name.id, "body_hash": "", "sig_hash": sha256_text(dump_node(stmt)), "line": stmt.lineno})
        ctx["ranges"].append((stmt.lineno, getattr(stmt, "end_lineno", stmt.lineno), did))


def _merge_duplicate_decls(decls):
    by_id, ordered = {}, []
    for d in decls:
        if d["id"] not in by_id:
            by_id[d["id"]] = d
            ordered.append(d)
        else:
            _merge_two_decls(by_id[d["id"]], d)
    return ordered


def _merge_two_decls(dst, src):
    dst["body_hash"] = _combine_hash(dst.get("body_hash", ""), src.get("body_hash", ""))
    dst["sig_hash"] = _combine_hash(dst.get("sig_hash", ""), src.get("sig_hash", ""))
    off = len(dst.get("local_imports", []))
    dst.setdefault("local_imports", []).extend(src.get("local_imports", []))
    for key in ("calls", "refs", "dynamics"):
        dst.setdefault(key, []).extend(_shift_limp_items(src.get(key, []), off))
    _extend_unique(dst.setdefault("strings", []), src.get("strings", []))
    _extend_unique(dst.setdefault("bases", []), [_shift_limp_str(b, off) for b in src.get("bases", [])])
    for ret_key in ("return_type", "return_val"):
        dst[ret_key] = SCAN.merge_type_str(dst.get(ret_key, ""), _shift_limp_str(src.get(ret_key, ""), off))
    for attr_key in ("self_attr_types", "self_attr_vals"):
        for k, v in src.get(attr_key, {}).items():
            dst.setdefault(attr_key, {})[k] = SCAN.merge_type_str(dst[attr_key].get(k, ""), _shift_limp_str(v, off))
    dst["has_side_effect"] = bool(dst.get("has_side_effect") or src.get("has_side_effect"))
    dst["is_fixture"] = bool(dst.get("is_fixture") or src.get("is_fixture"))
    dst["autouse"] = bool(dst.get("autouse") or src.get("autouse"))


def _combine_hash(a, b):
    return sha256_text(a + "\n" + b) if (a and b) else (a or b)


def _shift_limp_str(s, off):
    if off == 0 or "$li:" not in s:
        return s
    out = []
    for part in s.split("|"):
        if part.startswith("$li:"):
            num, sep, tail = part[4:].partition(".")
            suf = "()" if (not sep and num.endswith("()")) else ""
            num = num[:-2] if suf else num
            if num.isdigit():
                part = "$li:%d%s%s%s" % (int(num) + off, sep, tail, suf)
        out.append(part)
    return "|".join(out)


def _shift_limp_items(items, off):
    if off == 0:
        return list(items)
    out = []
    for item in items:
        copy = dict(item)
        if binds := copy.get("bindings"):
            copy["bindings"] = [("limp:%d" % (int(b[5:]) + off)) if b.startswith("limp:") and b[5:].isdigit() else b for b in binds]
        if rt := copy.get("receiver_type"):
            copy["receiver_type"] = _shift_limp_str(rt, off)
        if copy.get("receiver_kind") == "type" and copy.get("receiver"):
            copy["receiver"] = _shift_limp_str(copy["receiver"], off)
        out.append(copy)
    return out


def analyze_file(root, entry):
    rel = entry["rel_path"] if isinstance(entry, dict) else entry
    full = (entry.get("input_path") if isinstance(entry, dict) else "") or os.path.join(root, *rel.split("/"))
    content_hash = ""
    try:
        with open(full, "rb") as fh:
            raw = fh.read()
        content_hash = hashlib.sha256(raw).hexdigest()
        encoding, _ = tokenize.detect_encoding(io.BytesIO(raw).readline)
        source = raw.decode(encoding)
        tree, mod_st = ast.parse(source, filename=rel), symtable.symtable(source, rel, "exec")
    except (SyntaxError, ValueError, UnicodeDecodeError, LookupError, OSError):
        return {"rel_path": rel, "content_hash": content_hash, "syntax_error": True}

    base = rel.rsplit("/", 1)[-1]
    ctx = {
        "rel": rel, "test_file": (base.startswith("test_") or base.endswith("_test.py")) and base.endswith(".py"),
        "decls": [], "ranges": [], "mod_imports": [], "mod_bindings": {}, "mod_types": {}, "mod_vals": {},
        "deferred_funcs": [], "sites": {},
    }
    init_scanner = SCAN.BodyScanner(ctx, [mod_st], is_module=True)
    init_state = {"parts": [], "active": False, "binds": set()}
    walk_module(ctx, tree.body, mod_st, init_scanner, init_state)
    ctx["mod_bindings"], ctx["mod_types"], ctx["mod_vals"] = init_scanner.snapshot_state()
    for item in ctx["deferred_funcs"]:
        scan_deferred_func(ctx, item)
    decls = _merge_duplicate_decls(ctx["decls"])
    by_decl, init_comments = assign_comments(extract_comments(raw), ctx["ranges"])
    for d in decls:
        if c := by_decl.get(d["id"]):
            d["comments"] = c
    exports = {k: encoded for k, v in ctx["mod_bindings"].items() if (encoded := SCAN.encode_bindings(v))}
    return {
        "rel_path": rel, "content_hash": content_hash, "decls": decls,
        "imports": ctx["mod_imports"], "exports": exports,
        "init": {
            "body_hash": sha256_text("\n".join(init_state["parts"])) if init_state["active"] else "",
            "var_types": ctx["mod_types"], "var_vals": ctx["mod_vals"], "calls": init_scanner.calls, "refs": init_scanner.refs,
            "dynamics": init_scanner.dynamics, "comments": init_comments, "strings": init_scanner.strings,
        },
    }


def main():
    if len(sys.argv) != 3:
        sys.stderr.write("usage: py_analyzer.py <request.json> <response.json>\n")
        return 2
    with open(sys.argv[1], "r", encoding="utf-8") as fh:
        req = json.load(fh)
    load_scanner(req.get("scan_path", ""))
    root, results = req.get("root", ""), []
    for entry in req.get("files", []):
        rec = analyze_file(root, entry)
        results.append(rec)
        sys.stdout.write(rec["rel_path"] + "\n")
        sys.stdout.flush()
    with open(sys.argv[2], "w", encoding="utf-8") as fh:
        json.dump({"files": results}, fh, separators=(",", ":"))
    return 0


if __name__ == "__main__":
    sys.exit(main())
