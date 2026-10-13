"""Hand-counted offline examples, not evidence about JEV classification."""
import copy
import hashlib
import unittest

import jev_selection as selection


def example():
    labels = {"a": {"label": "읽기 필요", "reason": "Must read caller"},
              "b": {"label": "수정 필요", "reason": "Must change callee"},
              "c": {"label": "무관", "reason": "Different behavior"},
              "d": {"label": "판정 보류", "reason": "Insufficient declarations"}}
    case = {"id": "small", "split": "evaluation", "category": "mixed"}
    manifest = {"candidates": {"files": list(labels), "lessons": ["check"]},
                "file_labels": labels, "lesson_labels": {
        "check": {"label": "적용", "reason": "Boundary validation work"}}, "cases": [case]}
    request = {"state": "Current task", "questions": [
        {"ID": k, "Instructions": "Read directly?", "True": "Needed", "False": "Unrelated"}
        for k in labels]}
    qhash, ihash = selection.hashes(request)
    scores = {"a": .9, "b": .2, "c": .8, "d": .9}
    note = {"paths": ["a", "c", "d"], "named": 0, "selection": "discovered",
            "probabilities": scores, "requests": 1, "input_tokens": 10, "ms": 4,
            "input": {"state": "Current task", "model": "jev-test",
                      "question_hash": qhash, "input_hash": ihash}}
    record = {"request": request, "prepare": note, "capture_status": "succeeded",
              "used": {"read": ["a"], "edited": ["a"], "unused": ["c", "d"], "missed": ["b"]}}
    item = {"id": "small", "base": "frozen-base", "digest": "12", "files": record,
            "lessons": {"request": None, "prepare": {"types": ["check"], "fallback": "judge_off"}},
            "diff": ["a", "b", "new_test.go"], "outside": ["new_test.go"],
            "tool_counts": {"read": 1, "write": 3}}
    export = {"source": "frozen-source", "policy": "candidate", "origin": "jev", "cases": [item]}
    response = {"policy": "candidate", "id": "small", "kind": "files", "model": "jev-test",
                "question_hash": qhash, "input_hash": ihash, "answers": dict(scores),
                "origin": "jev", "revision": "unknown"}
    return manifest, export, response


class SelectionTests(unittest.TestCase):
    def report(self, manifest, export, responses=()):
        return selection.aggregate(manifest, [export], responses)["policies"]["candidate"]

    def test_hand_counted_precision_recall_and_held(self):
        manifest, export, response = example()
        report = self.report(manifest, export, [response])
        row = report["cases"][0]
        self.assertEqual(row["metrics"], {"tp": 1, "fp": 1, "fn": 1, "tn": 0,
                                         "held": 1, "held_selected": 1, "precision": .5, "recall": .5})
        self.assertEqual(row["held"], {"d": "Insufficient declarations"})
        self.assertEqual(report["totals"]["evaluation/files"]["precision"], .5)
        self.assertEqual(report["item_metrics"]["evaluation/lessons/check"]["tp"], 1)
        self.assertEqual(report["item_metrics"]["evaluation/files/b"]["fn"], 1)
        self.assertEqual(row["outside"], ["new_test.go"])
        self.assertEqual(report["cost"]["files"]["input_tokens"], {"n": 1, "median": 10, "p90": 10})
        self.assertEqual(report["quality_by_kind"]["files"], "검증 자료 있음")
        self.assertEqual(report["quality_by_kind"]["lessons"], "미검증")
        self.assertEqual(report["quality"], "미검증")
        self.assertEqual(selection.aggregate(manifest, [export], [response])["quality_comparison"], "미검증")

    def test_lesson_reasons_and_separate_measurements(self):
        manifest, export, _ = example()
        manifest["cases"], export["cases"] = [], []
        reasons = ("ranked", "below_threshold", "none", "judge_off", "judge_error")
        for i, reason in enumerate(reasons):
            case_id = "lesson-" + reason
            manifest["cases"].append({"id": case_id, "split": "evaluation", "category": "mixed"})
            called = reason in ("ranked", "below_threshold", "judge_error")
            given = {"types": ["check"] if reason == "ranked" else [], "selection": reason,
                     "fallback": "transport failed" if reason == "judge_error" else "",
                     "error": "transport failed" if reason == "judge_error" else "",
                     "requests": 2 if called else 0, "input_tokens": 20 if called else 0,
                     "ms": (i + 1) * 10 if called else 0}
            request = None
            if called:
                request = {"state": "Current task", "questions": [
                    {"ID": "check", "Instructions": "Applies?", "True": "Yes", "False": "No"}]}
                qhash, ihash = selection.hashes(request)
                given["input"] = {"state": request["state"], "model": "jev-test",
                                  "question_hash": qhash, "input_hash": ihash}
            export["cases"].append({"id": case_id, "base": "frozen-base", "digest": "12",
                                    "files": {}, "lessons": {"request": request, "prepare": given}})
        report = self.report(manifest, export)
        coverage = report["groups"]["evaluation/lessons/mixed/0"]["coverage"]
        for reason in reasons:
            self.assertEqual(coverage[reason], 1)
        self.assertNotIn("selected", coverage)
        self.assertEqual(report["cost"]["lessons"]["requests"], {"n": 5, "median": 2, "p90": 2})
        self.assertEqual(report["cost"]["lessons"]["input_tokens"], {"n": 5, "median": 20, "p90": 20})
        self.assertEqual(report["cost"]["lessons"]["ms"], {"n": 5, "median": 10, "p90": 50})
        self.assertEqual(report["cost"]["files"]["ms"], {"n": 0, "median": None, "p90": None})
        # Old notes lack measurements; missing fields are not synthetic zeroes.
        old = copy.deepcopy(export["cases"][0])
        old["id"] = "old"
        old["lessons"] = {"request": None, "prepare": {"types": []}}
        export["cases"].append(old)
        manifest["cases"].append({"id": "old", "split": "evaluation", "category": "mixed"})
        self.assertEqual(self.report(manifest, export)["cost"]["lessons"]["ms"]["n"], 5)

    def test_empty_missed_and_denominators(self):
        manifest, export, _ = example()
        item = export["cases"][0]
        item["files"] = {"request": None, "prepare": {"selection": "documents_only", "paths": []},
                         "capture_status": "succeeded",
                         "used": {"read": [], "edited": [], "unused": [], "missed": ["a", "b"]}}
        second = copy.deepcopy(item)
        second["id"] = "named"
        second["files"]["prepare"] = {"selection": "explicit", "named": 21, "paths": ["a"]}
        second["files"]["used"] = {"read": [], "edited": ["a"], "unused": [], "missed": ["b"]}
        export["cases"].append(second)
        manifest["cases"].append({"id": "named", "split": "evaluation", "category": "goal_fix"})
        third = copy.deepcopy(second)
        third["id"] = "named-small"
        third["files"]["prepare"]["named"] = 1
        export["cases"].append(third)
        manifest["cases"].append({"id": "named-small", "split": "evaluation", "category": "goal_fix"})
        report = self.report(manifest, export)
        zero = report["groups"]["evaluation/files/mixed/0"]
        named = report["groups"]["evaluation/files/goal_fix/>20"]
        self.assertEqual((zero["cases"], named["cases"]), (1, 1))
        self.assertEqual(report["groups"]["evaluation/files/goal_fix/1-20"]["cases"], 1)
        self.assertEqual(zero["coverage"]["empty_missed"], 2)
        self.assertEqual(zero["metrics"]["recall"], 0)
        self.assertIsNone(zero["metrics"]["precision"])
        self.assertEqual(zero["edited_recall"], 0)
        self.assertEqual(named["edited_recall"], .5)

    def test_missing_records_and_unfinished_capture(self):
        manifest, export, response = example()
        for status in ("pending", "failed", "interrupted"):
            with self.subTest(status=status):
                item = copy.deepcopy(export)
                item["cases"][0]["files"]["capture_status"] = status
                report = self.report(manifest, item, [response])
                self.assertEqual(report["quality_by_kind"]["files"], "미검증")
                group = report["groups"]["evaluation/files/mixed/0"]
                self.assertEqual(group["coverage"]["capture_" + status], 1)
                self.assertNotIn("capture_complete", group["coverage"])
        del export["cases"][0]["files"]["used"]
        group = self.report(manifest, export)["groups"]["evaluation/files/mixed/0"]
        self.assertEqual(group["coverage"]["capture_note_missing"], 1)
        export["cases"] = []
        report = self.report(manifest, export)
        self.assertEqual(report["groups"]["evaluation/files/mixed/0"]["coverage"]["note_missing"], 1)
        self.assertIsNone(report["cases"][0]["metrics"])
        self.assertEqual(report["quality"], "미검증")

    def test_no_actual_response_is_unverified(self):
        manifest, export, response = example()
        self.assertEqual(self.report(manifest, export)["quality"], "미검증")
        response["origin"] = "fake"
        self.assertEqual(self.report(manifest, export, [response])["quality"], "미검증")
        export["origin"] = "fake"
        response["origin"] = "jev"
        self.assertEqual(self.report(manifest, export, [response])["quality"], "미검증")

    def test_hash_model_identity_and_scores(self):
        manifest, export, response = example()
        for key in ("input_hash", "question_hash", "model", "id"):
            with self.subTest(key=key):
                wrong = dict(response, **{key: "wrong"})
                with self.assertRaises(ValueError):
                    self.report(manifest, export, [wrong])
        for bad in (float("nan"), float("inf"), -.1, 1.1, True, "0.8"):
            with self.subTest(score=bad):
                wrong = copy.deepcopy(response)
                wrong["answers"]["a"] = bad
                with self.assertRaises(ValueError):
                    self.report(manifest, export, [wrong])
        wrong = copy.deepcopy(response)
        del wrong["answers"]["a"]
        with self.assertRaises(ValueError):
            self.report(manifest, export, [wrong])
        wrong["error"] = "batch failed"
        self.assertEqual(self.report(manifest, export, [wrong])["quality"], "미검증")
        export["cases"][0]["files"]["request"]["state"] = "changed"
        with self.assertRaises(ValueError):
            self.report(manifest, export)

    def test_go_canonical_question_json(self):
        request = {"state": "한글", "questions": [
            {"False": "no", "True": "yes", "Instructions": "<&>\u2028\u2029", "ID": "b"},
            {"ID": "a", "Instructions": "q", "True": "t", "False": "f"}]}
        raw = b'[{"ID":"a","Instructions":"q","True":"t","False":"f"},{"ID":"b","Instructions":"\\u003c\\u0026\\u003e\\u2028\\u2029","True":"yes","False":"no"}]'
        self.assertEqual(selection.canonical(request["questions"]), raw)
        self.assertEqual(selection.hashes(request)[1], hashlib.sha256("한글\n".encode() + raw).hexdigest())

    def test_duplicates_labels_and_digests(self):
        manifest, export, response = example()
        variants = []
        duplicate = copy.deepcopy(manifest)
        duplicate["cases"].append(duplicate["cases"][0])
        variants.append((duplicate, [export], []))
        wrong_label = copy.deepcopy(manifest)
        wrong_label["cases"][0]["file_labels"] = {"absent": {"label": "읽기 필요", "reason": "not a candidate"}}
        variants.append((wrong_label, [export], []))
        duplicate_export = copy.deepcopy(export)
        duplicate_export["cases"].append(duplicate_export["cases"][0])
        variants.append((manifest, [duplicate_export], []))
        variants.append((manifest, [export], [response, response]))
        baseline = copy.deepcopy(export)
        baseline["policy"] = "baseline"
        baseline["cases"][0]["digest"] = "other"
        variants.append((manifest, [export, baseline], []))
        for m, exports, responses in variants:
            with self.subTest(data=(m, exports)):
                with self.assertRaises(ValueError):
                    selection.aggregate(m, exports, responses)

    def test_partial_comparison_and_engine_score_match(self):
        manifest, export, response = example()
        baseline = copy.deepcopy(export)
        baseline["policy"] = "baseline"
        result = selection.aggregate(manifest, [baseline, export], [response])
        self.assertFalse(result["comparison_complete"])
        self.assertEqual(result["quality_comparison"], "미검증")
        export["cases"][0]["files"]["prepare"]["probabilities"]["a"] = .7
        with self.assertRaises(ValueError):
            self.report(manifest, export, [response])


if __name__ == "__main__":
    unittest.main()
