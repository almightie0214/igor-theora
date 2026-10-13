"""Offline, standard-library-only aggregation of engine boundary exports.

No policy implementation, automatic labelling, network, credentials or DB access.
Metrics use selections made by the exported engine, never recreate them from scores.
"""
import argparse
from collections import Counter
import hashlib
import json
import math
from pathlib import Path
import statistics


LABELS = {
    "files": {"읽기 필요": True, "수정 필요": True, "무관": False, "판정 보류": None},
    "lessons": {"적용": True, "비적용": False, "판정 보류": None},
}


def unique(items, key):
    result = {}
    for item in items:
        name = key(item)
        if name in result:
            raise ValueError(f"duplicate: {name}")
        result[name] = item
    return result


def canonical(questions):
    unique(questions, lambda q: q["ID"])
    ordered = []
    for q in sorted(questions, key=lambda q: q["ID"]):
        if set(q) != {"ID", "Instructions", "True", "False"}:
            raise ValueError("question fields differ from JudgeQuestion")
        if not all(isinstance(v, str) for v in q.values()):
            raise ValueError("question fields must be strings")
        ordered.append({k: q[k] for k in ("ID", "Instructions", "True", "False")})
    text = json.dumps(ordered, ensure_ascii=False, separators=(",", ":"))
    # encoding/json.Marshal escapes HTML and these two Unicode separators.
    for char, escaped in (("<", "\\u003c"), (">", "\\u003e"), ("&", "\\u0026"),
                          ("\u2028", "\\u2028"), ("\u2029", "\\u2029")):
        text = text.replace(char, escaped)
    return text.encode("utf-8")


def hashes(request):
    data = canonical(request["questions"])
    return (hashlib.sha256(data).hexdigest(),
            hashlib.sha256(request["state"].encode("utf-8") + b"\n" + data).hexdigest())


def labels_for(manifest, case, kind):
    field = "file_labels" if kind == "files" else "lesson_labels"
    labels = dict(manifest.get(field, {}))
    labels.update(case.get(field, {}))
    universe = set(manifest["candidates"][kind])
    if set(labels) != universe:
        raise ValueError(f"label outside candidate universe: {case['id']} {kind}")
    for item in labels.values():
        if item["label"] not in LABELS[kind] or not item.get("reason"):
            raise ValueError("invalid label or missing human rationale")
    return labels


def scores_valid(answers, ids, partial=False):
    if set(answers) - ids or (not partial and set(answers) != ids):
        raise ValueError("missing or unknown answer")
    for score in answers.values():
        if isinstance(score, bool) or not isinstance(score, (int, float)):
            raise ValueError("non-numeric score")
        if not math.isfinite(score) or not 0 <= score <= 1:
            raise ValueError("invalid score")


def check_request(record, response, policy, case_id, kind):
    request, note = record.get("request"), record.get("prepare")
    input_note = note.get("input") if note else None
    if request is None:
        if input_note or response:
            raise ValueError("uncalled selection has input or response")
        return True, "not_called"
    if not input_note or request["state"] != input_note["state"]:
        raise ValueError("request state and prepare note differ")
    qhash, ihash = hashes(request)
    if (qhash, ihash) != (input_note["question_hash"], input_note["input_hash"]):
        raise ValueError("request hash mismatch")
    ids = {q["ID"] for q in request["questions"]}
    if not response:
        return False, "response_missing"
    for key, expected in (("policy", policy), ("id", case_id), ("kind", kind),
                          ("model", input_note["model"]), ("input_hash", ihash),
                          ("question_hash", qhash)):
        if response.get(key) != expected:
            raise ValueError(f"response {key} mismatch")
    error = bool(response.get("error"))
    scores_valid(response.get("answers", {}), ids, partial=error)
    if error:
        return False, "response_error"
    note_scores = note.get("probabilities" if kind == "files" else "scores", {})
    if note_scores != response["answers"]:
        raise ValueError("response and exported engine scores differ; rerun engine with frozen answers")
    if response.get("origin") != "jev":
        return False, "fake_response"
    return True, "response_verified"


def metric(selected, labels, kind):
    if len(selected) != len(set(selected)) or set(selected) - set(labels):
        raise ValueError("duplicate or unknown selection")
    picked = set(selected)
    counts = Counter(tp=0, fp=0, fn=0, tn=0, held=0, held_selected=0)
    held = {}
    for name, item in labels.items():
        positive = LABELS[kind][item["label"]]
        if positive is None:
            counts["held"] += 1
            counts["held_selected"] += name in picked
            held[name] = item["reason"]
        else:
            key = ("tp" if positive else "fp") if name in picked else ("fn" if positive else "tn")
            counts[key] += 1
    return dict(counts), held


def rates(counts):
    result = dict(counts)
    for key, numerator, denominator in (("precision", "tp", ("tp", "fp")),
                                         ("recall", "tp", ("tp", "fn"))):
        total = sum(counts.get(k, 0) for k in denominator)
        result[key] = counts.get(numerator, 0) / total if total else None
    return result


def capture_coverage(record, selected, universe):
    status, used = record.get("capture_status", "pending"), record.get("used")
    if status != "succeeded":
        return {"capture_" + status: 1}
    if used is None:
        return {"capture_note_missing": 1}
    for key in ("read", "edited", "unused", "missed"):
        values = used[key]
        if len(values) != len(set(values)) or set(values) - universe:
            raise ValueError("invalid capture paths")
    if set(used["missed"]) & set(selected):
        raise ValueError("selected file recorded as missed")
    if any(set(used[k]) - set(selected) for k in ("read", "edited", "unused")):
        raise ValueError("capture use outside selection")
    if set(used["unused"]) != set(selected) - set(used["read"]) - set(used["edited"]):
        raise ValueError("unused partition differs from selection")
    edited = len(used["edited"])
    missed = len(used["missed"])
    return {"capture_complete": 1, "edited_hit": edited, "missed": missed,
            "empty_missed": missed if not selected else 0}


def cost(values):
    if not values:
        return {"n": 0, "median": None, "p90": None}
    values = sorted(values)
    return {"n": len(values), "median": statistics.median(values),
            "p90": values[math.ceil(.9 * len(values)) - 1]}


def summarize_policy(manifest, cases, export, responses):
    records = unique(export["cases"], lambda c: c["id"])
    if set(records) - set(cases):
        raise ValueError("export contains unknown case")
    if not export.get("source") or export.get("origin") not in ("fake", "jev"):
        raise ValueError("export source/origin required")
    groups, rows = {}, []
    costs = {kind: {k: [] for k in ("requests", "input_tokens", "ms")} for kind in LABELS}
    totals, item_counts = {}, {}
    complete = {kind: export["origin"] == "jev" for kind in LABELS}
    actual_evaluation = {kind: False for kind in LABELS}
    for case_id, case in cases.items():
        item = records.get(case_id)
        for kind in LABELS:
            labels = labels_for(manifest, case, kind)
            record = item.get(kind, {}) if item else {}
            note = record.get("prepare")
            selected = note.get("paths" if kind == "files" else "types", []) if note else []
            reason = (note.get("selection") or note.get("fallback") or "selected") if note else "note_missing"
            named = note.get("named", 0) if note else 0
            branch = "0" if named == 0 else ("1-20" if named <= 20 else ">20")
            key = f"{case.get('split', 'evaluation')}/{kind}/{case['category']}/{branch}"
            group = groups.setdefault(key, {"cases": 0, "coverage": Counter(), "counts": Counter()})
            group["cases"] += 1
            group["coverage"][reason] += 1
            response = responses.get((export["policy"], case_id, kind))
            verified, request_status = check_request(record, response, export["policy"], case_id, kind)
            if record.get("request") and set(q["ID"] for q in record["request"]["questions"]) - set(labels):
                raise ValueError("question outside manifest candidates")
            if verified and request_status == "response_verified" and case.get("split") == "evaluation":
                actual_evaluation[kind] = True
            counts, held = metric(selected, labels, kind)
            group["coverage"][request_status] += 1
            # Missing selection note is coverage, never an empty successful selection.
            if note:
                group["counts"].update(counts)
                prefix = f"{case.get('split', 'evaluation')}/{kind}"
                totals.setdefault(prefix, Counter()).update(counts)
                for name, label in labels.items():
                    one, _ = metric([name] if name in selected else [], {name: label}, kind)
                    item_counts.setdefault(prefix + "/" + name, Counter()).update(one)
            else:
                verified = False
            if kind == "files":
                capture = capture_coverage(record, selected, set(labels))
                group["coverage"].update(capture)
                verified = verified and bool(capture.get("capture_complete"))
            for field in costs[kind]:
                if note and field in note:
                    costs[kind][field].append(note[field])
            complete[kind] = complete[kind] and verified
            rows.append({"id": case_id, "kind": kind, "branch": branch, "reason": reason,
                         "request": request_status, "selected": selected,
                         "metrics": rates(counts) if note else None, "held": held,
                         "missed": record.get("used", {}).get("missed", []) if record.get("used") else None,
                         "diff": item.get("diff") if item else None,
                         "outside": item.get("outside") if item else None,
                         "tool_counts": item.get("tool_counts") if item else None})
    for group in groups.values():
        group["coverage"] = dict(group["coverage"])
        group["metrics"] = rates(group.pop("counts"))
        hit, miss = (group["coverage"].get(k, 0) for k in ("edited_hit", "missed"))
        group["edited_recall"] = hit / (hit + miss) if hit + miss else None
    quality = {kind: "검증 자료 있음" if complete[kind] and actual_evaluation[kind] else "미검증"
               for kind in LABELS}
    return {"source": export["source"], "origin": export["origin"], "quality_by_kind": quality,
            "quality": "검증 자료 있음" if all(q == "검증 자료 있음" for q in quality.values()) else "미검증",
            "metric_scope": "engine selections vs human labels; fake = contract only",
            "groups": groups, "totals": {k: rates(v) for k, v in totals.items()},
            "item_metrics": {k: rates(v) for k, v in item_counts.items()},
            "cases": rows, "cost": {kind: {k: cost(v) for k, v in fields.items()}
                                     for kind, fields in costs.items()}}


def aggregate(manifest, exports, response_list=()):
    cases = unique(manifest["cases"], lambda c: c["id"])
    policies = unique(exports, lambda e: e["policy"])
    responses = unique(response_list, lambda r: (r["policy"], r["id"], r["kind"]))
    for policy, case_id, kind in responses:
        if policy not in policies or case_id not in cases or kind not in LABELS:
            raise ValueError("response for unknown policy/case/kind")
    identities = {}
    for export in exports:
        for item in export["cases"]:
            identity = (item["base"], item["digest"])
            if item["id"] in identities and identities[item["id"]] != identity:
                raise ValueError("different base or digest in comparison")
            identities[item["id"]] = identity
    summaries = {p: summarize_policy(manifest, cases, e, responses) for p, e in policies.items()}
    paired = {"baseline", "candidate"} <= policies.keys()
    verified = paired and all(s["quality"] == "검증 자료 있음" for s in summaries.values())
    return {"quality_comparison": "운영자 채택 판정 필요" if verified else "미검증",
            "comparison_complete": verified,
            "limitations": ["fake/offline PASS is not JEV quality PASS",
                            "unknown serving revision: equal model alias does not prove equal revision",
                            "development cases are not independent evaluation; coverage is not accuracy"],
            "policies": summaries}


def load(path):
    return json.loads(Path(path).read_text(encoding="utf-8"))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--manifest", required=True)
    parser.add_argument("--export", action="append", required=True)
    parser.add_argument("--responses", help="JSON array of frozen response records; optional")
    args = parser.parse_args()
    try:
        result = aggregate(load(args.manifest), [load(p) for p in args.export],
                           load(args.responses) if args.responses else [])
    except (ValueError, KeyError, TypeError) as err:
        parser.exit(2, f"invalid evaluation input: {err}\n")
    print(json.dumps(result, ensure_ascii=False, indent=2, allow_nan=False))


if __name__ == "__main__":
    main()
