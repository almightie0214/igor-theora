"""Verify the official-evaluator boundary without Docker or model requests."""

import contextlib
import hashlib
import io
import json
from pathlib import Path
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

import bench
import environment
import runner
from runner import write_json


class EvaluationContract(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        write_json(self.root / 'run.json', {'label': 'example', 'instances': [
            {'instance_id': 'sympy__sympy-1', 'status': 'done'},
            {'instance_id': 'sympy__sympy-2', 'status': 'error'}]})
        for name in ('predictions.jsonl', 'eval-dataset.jsonl'):
            (self.root / name).write_text('{}\n', encoding='utf-8')
        self.stack = contextlib.ExitStack()
        self.addCleanup(self.stack.close)
        self.stack.enter_context(patch.object(bench, 'harness_info', return_value={
            'version': '5.0.2', 'commit': bench.SWE_COMMIT}))
        self.stack.enter_context(patch.object(bench, 'require_linux_docker'))
        self.stack.enter_context(contextlib.redirect_stdout(io.StringIO()))

    def test_evaluation_uses_local_inputs_and_fresh_report_directory(self):
        identifiers = []

        def evaluate(command, cwd):
            identifier = command[command.index('--run_id') + 1]
            identifiers.append(identifier)
            self.assertEqual(command[1:3], ['-X', 'utf8'])
            self.assertTrue(command[3].endswith('evaluate_entry.py'))
            self.assertEqual(command[command.index('--dataset_name') + 1],
                             str(self.root / 'eval-dataset.jsonl'))
            self.assertEqual(command[command.index('--predictions_path') + 1],
                             str(self.root / 'predictions.jsonl'))
            report = Path(cwd) / 'logs/evaluation' / identifier / 'results.json'
            report.parent.mkdir(parents=True)
            write_json(report, {'resolved_instances': 1})
            return SimpleNamespace(returncode=0)

        with patch.object(bench.subprocess, 'run', side_effect=evaluate):
            bench.evaluate(self.root)
            bench.evaluate(self.root)
        self.assertEqual(len(set(identifiers)), 2)
        summary = json.loads((self.root / 'summary.json').read_text())
        self.assertEqual(summary['resolved_percent'], 50)
        metadata = json.loads((self.root / 'evaluation.json').read_text())
        self.assertEqual(metadata['run_id'], identifiers[-1])
        self.assertEqual(metadata['harness']['commit'], bench.SWE_COMMIT)

    def test_failed_or_missing_evaluation_does_not_reuse_an_old_score(self):
        write_json(self.root / 'old.json', {'resolved_instances': 2})
        for exit_code in (0, 2):
            with self.subTest(exit_code=exit_code):
                write_json(self.root / 'evaluation.json', {'status': 'complete', 'exit_code': 0, 'report': 'old.json'})
                self.assertEqual(bench.report(self.root)['resolved'], 2)
                with patch.object(bench.subprocess, 'run', return_value=SimpleNamespace(returncode=exit_code)):
                    with self.assertRaises(RuntimeError):
                        bench.evaluate(self.root)
                saved = json.loads((self.root / 'summary.json').read_text())
                self.assertIsNone(saved['resolved'])
                self.assertIsNone(bench.report(self.root)['resolved'])
                metadata = json.loads((self.root / 'evaluation.json').read_text())
                self.assertEqual(metadata['exit_code'], exit_code)
                self.assertNotEqual(metadata['report'], 'old.json')

    def test_interrupted_evaluation_clears_previous_score_before_launch(self):
        write_json(self.root / 'old.json', {'resolved_instances': 2})
        write_json(self.root / 'evaluation.json', {'status': 'complete', 'exit_code': 0, 'report': 'old.json'})
        self.assertEqual(bench.report(self.root)['resolved'], 2)

        def interrupt(*_args, **_kwargs):
            metadata = json.loads((self.root / 'evaluation.json').read_text())
            summary = json.loads((self.root / 'summary.json').read_text())
            self.assertIsNone(metadata['exit_code'])
            self.assertNotEqual(metadata['report'], 'old.json')
            self.assertIsNone(summary['resolved'])
            raise KeyboardInterrupt

        with patch.object(bench.subprocess, 'run', side_effect=interrupt):
            with self.assertRaises(KeyboardInterrupt):
                bench.evaluate(self.root)
        self.assertIsNone(bench.report(self.root)['resolved'])
        metadata = json.loads((self.root / 'evaluation.json').read_text())
        self.assertEqual(metadata['status'], 'interrupted')
        self.assertIsNone(metadata['exit_code'])


class ImagePreparationContract(unittest.TestCase):
    def test_failed_rebuild_keeps_all_existing_image_pins(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            rows = [{'instance_id': f'sympy__sympy-{i}', 'repo': 'sympy/sympy',
                     'base_commit': 'a' * 40, 'problem_statement': 'Fix it',
                     'image': f'swebench/example{i}:latest'} for i in (1, 2)]
            raw = ''.join(json.dumps(row) + '\n' for row in rows).encode()
            (root / 'eval-dataset.jsonl').write_bytes(raw)
            write_json(root / 'manifest.json', {'revision': 'f' * 40, 'instances': rows,
                       'instance_ids': [row['instance_id'] for row in rows],
                       'eval_dataset_sha256': hashlib.sha256(raw).hexdigest()})
            pins = [{'instance_id': row['instance_id'],
                     'official_image': row['image'].replace(':latest', '@sha256:' + 'b' * 64),
                     'solver_image': 'sha256:' + 'c' * 64} for row in rows]
            write_json(root / 'solver-images.json', {'revision': 'f' * 40, 'images': pins})
            with patch.object(bench, 'require_linux_docker'), patch.object(runner, 'pin_image') as pull,                     patch.object(environment, 'solver_image_present', return_value=False):
                with patch.object(environment, 'ensure_solver_image', side_effect=[
                    'sha256:' + 'd' * 64, RuntimeError('build failed')
                ]) as build, contextlib.redirect_stdout(io.StringIO()):
                    with self.assertRaisesRegex(RuntimeError, 'build failed'):
                        bench.prepare_images(root)
            pull.assert_not_called()
            self.assertEqual([call.args[0] for call in build.call_args_list],
                             [entry['official_image'] for entry in pins])
            saved = json.loads((root / 'solver-images.json').read_text())['images']
            self.assertEqual([entry['official_image'] for entry in saved],
                             [entry['official_image'] for entry in pins])
            self.assertEqual(len(saved), 2)
            self.assertEqual(saved[1]['solver_image'], pins[1]['solver_image'])
            self.assertEqual((root / 'eval-dataset.jsonl').read_bytes(), raw)


if __name__ == '__main__':
    unittest.main()


class EvaluatorEntry(unittest.TestCase):
    def test_force_lf_keeps_container_bound_files_free_of_cr(self):
        import evaluate_entry
        original = Path.write_text
        try:
            evaluate_entry.force_lf()
            with tempfile.TemporaryDirectory() as folder:
                target = Path(folder) / 'eval.sh'
                target.write_text('#!/bin/bash\necho ok\n')
                self.assertNotIn(b'\r', target.read_bytes())
        finally:
            Path.write_text = original


class UsageSummary(unittest.TestCase):
    def test_stage_rows_skipped_but_failed_requests_with_tokens_counted(self):
        with tempfile.TemporaryDirectory() as folder:
            run = Path(folder)
            write_json(run / 'run.json', {'label': 'x', 'instances': [{'instance_id': 'a__a-1', 'status': 'done'}]})
            (run / 'a__a-1').mkdir()
            write_json(run / 'a__a-1' / 'runs.json', [
                {'model': '', 'input_tokens': 0, 'cached_input_tokens': 0, 'output_tokens': 0},
                {'model': '', 'input_tokens': 500, 'cached_input_tokens': 0, 'output_tokens': 0},
                {'model': 'codex/m', 'input_tokens': 10, 'cached_input_tokens': 4, 'output_tokens': 2}])
            with contextlib.redirect_stdout(io.StringIO()):
                bench.report(run)
            usage = json.loads((run / 'summary.json').read_text())['usage_by_model']
            self.assertEqual(set(usage), {'unspecified', 'codex/m'})
            self.assertEqual(usage['unspecified']['input_tokens'], 500)
            self.assertEqual(usage['codex/m']['uncached_input_tokens'], 6)
