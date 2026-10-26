"""Dataset selection and the solver/evaluator data boundary."""

import hashlib
import json
import sys
import tempfile
import types
import unittest
from pathlib import Path
from unittest.mock import Mock, patch

from dataset import prepare, validate_instance


def task(number):
    return {
        "instance_id": f"sympy__sympy-{number}",
        "repo": "sympy/sympy",
        "base_commit": "a" * 40,
        "problem_statement": f"Fix issue {number}.",
        "image": f"swebench/sweb.eval.x86_64.sympy_1776_sympy-{number}:latest",
        "patch": "GOLD SOLUTION",
        "test_patch": "SECRET TESTS",
        "hints_text": "EXTRA HINTS",
        "FAIL_TO_PASS": ["hidden::test"],
        "eval_script": "PRIVATE EVALUATOR",
    }


class DatasetPreparation(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)

    def rows_file(self, rows, name="rows.jsonl"):
        path = self.root / name
        path.write_text("".join(json.dumps(row) + "\n" for row in rows), encoding="utf-8")
        return path

    def test_selection_is_reproducible_and_solver_input_has_no_answers(self):
        rows = [task(number) for number in range(10)]
        first = prepare(self.root / "first", rows_file=self.rows_file(rows), count=4, seed=23)
        second = prepare(
            self.root / "second", rows_file=self.rows_file(rows[::-1], "reversed.jsonl"),
            count=4, seed=23,
        )
        self.assertEqual(first["instance_ids"], second["instance_ids"])
        self.assertEqual(first["instances"], second["instances"])
        self.assertEqual(first["instance_ids"], sorted(first["instance_ids"]))
        self.assertEqual(first["source"], "local-jsonl")
        self.assertTrue(first["revision"].startswith("sha256:"))
        manifest = json.loads((self.root / "first/manifest.json").read_text())
        self.assertEqual(manifest, first)
        fields = {"instance_id", "repo", "base_commit", "problem_statement", "image"}
        self.assertTrue(all(set(row) == fields for row in manifest["instances"]))
        self.assertNotIn("GOLD SOLUTION", json.dumps(manifest))
        evaluation = (self.root / "first/eval-dataset.jsonl").read_bytes()
        self.assertEqual(hashlib.sha256(evaluation).hexdigest(), first["eval_dataset_sha256"])
        selected = [json.loads(line) for line in evaluation.splitlines()]
        self.assertEqual([row["instance_id"] for row in selected], first["instance_ids"])
        self.assertTrue(all(row["patch"] == "GOLD SOLUTION" for row in selected))

    def test_explicit_ids_preserve_order_and_require_every_id(self):
        path = self.rows_file([task(1), task(2), task(3)])
        wanted = ["sympy__sympy-3", "sympy__sympy-1"]
        manifest = prepare(self.root / "explicit", rows_file=path, instances=wanted)
        self.assertEqual(manifest["instance_ids"], wanted)
        for ids in [[wanted[0], wanted[0]], ["sympy__sympy-999"]]:
            with self.subTest(ids=ids), self.assertRaises(ValueError):
                prepare(self.root / "invalid", rows_file=path, instances=ids)
            self.assertFalse((self.root / "invalid").exists())

    def test_invalid_rows_and_selection_leave_no_output(self):
        invalid = [
            [],
            [None],
            [task(1), task(1)],
            [{**task(1), "instance_id": "../escape"}],
            [{**task(1), "repo": "../sympy"}],
            [{**task(1), "base_commit": "main"}],
            [{**task(1), "problem_statement": ""}],
            [{**task(1), "image": "--privileged"}],
            [{**task(1), "image": "swebench/image:tag;command"}],
            [{key: value for key, value in task(1).items() if key != "image"}],
        ]
        for rows in invalid:
            with self.subTest(rows=rows), self.assertRaises(ValueError):
                prepare(self.root / "invalid", rows_file=self.rows_file(rows))
            self.assertFalse((self.root / "invalid").exists())
        for count in [0, -1, 2, True]:
            with self.subTest(count=count), self.assertRaises(ValueError):
                prepare(self.root / "invalid", rows_file=self.rows_file([task(1)]), count=count)
        self.assertFalse((self.root / "invalid").exists())

    def test_existing_output_and_failed_write_preserve_state(self):
        path = self.rows_file([task(1)])
        output = self.root / "existing"
        output.mkdir()
        (output / "keep").write_text("unchanged")
        with self.assertRaises(FileExistsError):
            prepare(output, rows_file=path)
        self.assertEqual((output / "keep").read_text(), "unchanged")
        with patch.object(Path, "write_bytes", side_effect=OSError("disk full")):
            with self.assertRaisesRegex(OSError, "disk full"):
                prepare(self.root / "failed", rows_file=path)
        self.assertFalse((self.root / "failed").exists())
        self.assertEqual(sorted(p.name for p in self.root.iterdir()), ["existing", "rows.jsonl"])

    def test_only_official_image_references_and_exact_commit_ids_are_accepted(self):
        row = task(1)
        row["image"] = "docker.io/swebench/image@sha256:" + "b" * 64
        self.assertEqual(validate_instance(row)["image"], row["image"])
        for value in ["other/image:latest", "swebench/../escape", "swebench/image\n"]:
            with self.subTest(image=value), self.assertRaises(ValueError):
                validate_instance({**row, "image": value})

    def test_online_download_uses_resolved_revision_and_records_it(self):
        resolved = "c" * 40
        api = Mock()
        api.dataset_info.return_value = types.SimpleNamespace(sha=resolved)
        loader = Mock(return_value=[task(1)])
        modules = {
            "datasets": types.SimpleNamespace(load_dataset=loader),
            "huggingface_hub": types.SimpleNamespace(HfApi=lambda: api),
        }
        with patch.dict(sys.modules, modules):
            manifest = prepare(self.root / "online", revision="main")
        api.dataset_info.assert_called_once_with("SWE-bench/SWE-bench_Verified", revision="main")
        loader.assert_called_once_with("SWE-bench/SWE-bench_Verified", revision=resolved, split="test")
        self.assertEqual(manifest["revision"], resolved)
        self.assertEqual(manifest["source"], "huggingface")
        self.assertNotIn("source_sha256", manifest)


if __name__ == "__main__":
    unittest.main()
