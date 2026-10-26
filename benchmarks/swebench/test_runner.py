import hashlib
import contextlib
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import runner
import bench


class RunnerContract(unittest.TestCase):
    def test_image_pinning_preserves_requested_digest_and_ignores_other_aliases(self):
        requested = 'swebench/example@sha256:' + 'a' * 64
        aliases = ['swebench/another@sha256:' + 'b' * 64, requested]

        def command(*args, **_kwargs):
            return json.dumps([{'RepoDigests': aliases}]) if args[0] == 'image' else ''

        with patch.object(runner, 'docker', side_effect=command) as docker:
            self.assertEqual(runner.pin_image(requested), requested)
            self.assertEqual(docker.call_count, 1)
            self.assertEqual(runner.pin_image('docker.io/swebench/example:latest'), requested)

    def test_staging_contains_only_solver_inputs_and_selected_auth(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            binary = root / 'theora'
            binary.write_bytes(b'ELF fixture')
            auth = root / 'auth'
            auth.mkdir()
            (auth / 'codex-auth.json').write_text('SECRET')
            (auth / 'codex-auth-backup.json').write_text('DO NOT COPY')
            (auth / 'accounts.json').write_text('{}')
            (auth / 'telegram.json').write_text('DO NOT COPY')
            (auth / 'mcp.json').write_text('DO NOT COPY')
            (root / 'eval-dataset.jsonl').write_text('GOLD')
            instance = {'instance_id': 'sympy__sympy-1', 'repo': 'sympy/sympy',
                        'base_commit': 'a' * 40, 'problem_statement': 'Fix it',
                        'image': 'swebench/example:latest', 'test_patch': 'GOLD'}
            stage = root / 'stage'
            runner.stage_inputs(stage, instance, binary, {'roles': {}}, auth)
            copied = {p.relative_to(stage).as_posix() for p in stage.rglob('*') if p.is_file()}
            self.assertEqual(copied, {'theora', 'solve.py', 'input.json', 'settings.json',
                                      'auth/codex-auth.json', 'auth/accounts.json'})
            self.assertNotIn('test_patch', json.loads((stage / 'input.json').read_text()))
            self.assertNotIn('GOLD', (stage / 'input.json').read_text())

    def test_suite_keeps_failed_instances_and_pins_evaluation_images(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            prepared, output = root / 'prepared', root / 'output'
            prepared.mkdir()
            rows = [self.row('sympy__sympy-1'), self.row('sympy__sympy-2')]
            raw = ''.join(json.dumps(row) + '\n' for row in rows).encode()
            (prepared / 'eval-dataset.jsonl').write_bytes(raw)
            (prepared / 'manifest.json').write_text(json.dumps({
                'dataset': 'SWE-bench/SWE-bench_Verified', 'revision': 'b' * 40,
                'source': 'huggingface', 'instance_ids': [r['instance_id'] for r in rows],
                'instances': rows, 'eval_dataset_sha256': hashlib.sha256(raw).hexdigest()}))
            runner.write_json(prepared / 'solver-images.json', {
                'revision': 'b' * 40, 'images': [
                    {'instance_id': row['instance_id'], 'official_image': 'swebench/example@sha256:' + 'c' * 64,
                     'solver_image': 'sha256:' + 'd' * 64} for row in rows]})
            (root / 'codex-auth.json').write_text('{}')
            binary = root / 'theora'
            binary.write_bytes(b'fixture')
            settings = root / 'settings.json'
            settings.write_text('{"roles": {}}', encoding='utf-8-sig')
            digest = 'swebench/example@sha256:' + 'c' * 64

            def attempt(instance, target, *_args):
                self.assertEqual(instance['image'], digest)
                target.mkdir()
                if instance['instance_id'].endswith('-2'):
                    raise RuntimeError('container did not start')
                (target / 'patch.diff').write_text('diff --git a/a b/a\n')
                return {'instance_id': instance['instance_id'], 'status': 'done',
                        'image_digest': digest, 'wall_seconds': 3}

            with patch.object(runner, 'run_instance', side_effect=attempt):
                result = runner.run_suite(prepared, output, binary, settings, root, 60, 'test')
            predictions = [json.loads(line) for line in (output / 'predictions.jsonl').read_text().splitlines()]
            evaluation = [json.loads(line) for line in (output / 'eval-dataset.jsonl').read_text().splitlines()]
            self.assertEqual(len(predictions), 2)
            self.assertEqual(predictions[1]['model_patch'], '')
            self.assertEqual(evaluation[0]['image'], digest)
            self.assertEqual(result['instances'][1]['status'], 'error')
            self.assertFalse((output / 'auth').exists())
            with self.assertRaises(FileExistsError):
                runner.run_suite(prepared, output, binary, settings, root, 60, 'test')

    def test_dataset_tampering_stops_before_creating_run(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            (root / 'eval-dataset.jsonl').write_text('changed')
            (root / 'manifest.json').write_text(json.dumps({'eval_dataset_sha256': 'bad'}))
            with self.assertRaises(ValueError):
                runner.run_suite(root, root / 'out', root / 'bin', root / 'config', root, 60, 'test')
            self.assertFalse((root / 'out').exists())

    def test_invalid_patch_encoding_fails_only_its_instance(self):
        with tempfile.TemporaryDirectory() as folder:
            output = Path(folder)
            rows = [self.row('sympy__sympy-1'), self.row('sympy__sympy-2')]
            metadata = {'label': 'test', 'instances': []}

            def attempt(instance, target, *_args):
                target.mkdir()
                candidate = b'\xff' if instance['instance_id'].endswith('-1') else b'diff --git a/a b/a\n'
                (target / 'patch.diff').write_bytes(candidate)
                return {'instance_id': instance['instance_id'], 'status': 'done'}

            with patch.object(runner, 'run_instance', side_effect=attempt) as attempts:
                result = runner._run_instances(output, output / 'binary', {}, 60, 'test',
                                               {'instances': rows}, rows, metadata, None)
            predictions = [json.loads(line) for line in (output / 'predictions.jsonl').read_text().splitlines()]
            evaluation = [json.loads(line) for line in (output / 'eval-dataset.jsonl').read_text().splitlines()]
            self.assertEqual(attempts.call_count, 2)
            self.assertEqual([row['status'] for row in result['instances']], ['error', 'done'])
            self.assertEqual(predictions[0]['model_patch'], '')
            self.assertEqual(predictions[1]['model_patch'], 'diff --git a/a b/a\n')
            self.assertEqual(len(evaluation), 2)
            self.assertEqual(json.loads((output / rows[0]['instance_id'] / 'result.json').read_text())['status'], 'error')

    def test_bad_result_metadata_becomes_a_recordable_error(self):
        good = {'instance_id': 'sympy__sympy-1', 'status': 'done'}
        for changed in [{'instance_id': '../other'}, {'status': []}, {'status': {}},
                        {'wall_seconds': 10 ** 400}, {'wall_seconds': float('nan')}]:
            with self.subTest(changed=changed):
                with self.assertRaises(ValueError):
                    runner.validate_result({**good, **changed}, good['instance_id'])

    def test_incomplete_or_foreign_image_pins_are_rejected(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            manifest = {'revision': 'a' * 40, 'instance_ids': ['sympy__sympy-1']}
            self.assertEqual(runner.read_image_pins(root, manifest), {})
            with self.assertRaises(ValueError):
                runner.read_image_pins(root, manifest, require_complete=True)
            entry = {'instance_id': 'sympy__sympy-1', 'official_image': 'swebench/example@sha256:' + 'c' * 64,
                     'solver_image': 'sha256:' + 'd' * 64}
            for revision, images in [('wrong', [entry]), (manifest['revision'], []),
                                     (manifest['revision'], [entry, entry]),
                                     (manifest['revision'], [{**entry, 'official_image': 'swebench/example:latest'}])]:
                runner.write_json(root / 'solver-images.json', {'revision': revision, 'images': images})
                with self.assertRaises(ValueError):
                    runner.read_image_pins(root, manifest, require_complete=True)

    def test_report_counts_official_results_and_cache_without_self_grading(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            runner.write_json(root / 'run.json', {'label': 'review-after', 'instances': [
                {'instance_id': 'sympy__sympy-1', 'status': 'done', 'wall_seconds': 10},
                {'instance_id': 'sympy__sympy-2', 'status': 'error'}]})
            traces = root / 'sympy__sympy-1'
            traces.mkdir()
            runner.write_json(traces / 'runs.json', [
                {'model': 'chosen', 'input_tokens': 100, 'cached_input_tokens': 60, 'output_tokens': 5},
                {'model': 'chosen', 'input_tokens': 50, 'cached_input_tokens': 20, 'output_tokens': 3}])
            with contextlib.redirect_stdout(io.StringIO()):
                summary = bench.report(root)
            self.assertIsNone(summary['resolved'])
            self.assertEqual(summary['solver_statuses'], {'done': 1, 'error': 1})
            self.assertEqual(summary['usage_by_model']['chosen'], {
                'input_tokens': 150, 'cached_input_tokens': 80, 'output_tokens': 8,
                'uncached_input_tokens': 70})
            runner.write_json(root / 'official.json', {'resolved_instances': 1})
            for code, expected in [(1, None), (0, 50)]:
                runner.write_json(root / 'evaluation.json', {'status': 'complete' if code == 0 else 'failed',
                                                           'exit_code': code, 'report': 'official.json'})
                with contextlib.redirect_stdout(io.StringIO()):
                    summary = bench.report(root)
                self.assertEqual(summary['resolved_percent'], expected)

    @staticmethod
    def row(instance_id):
        return {'instance_id': instance_id, 'repo': 'sympy/sympy', 'base_commit': 'a' * 40,
                'problem_statement': 'Fix it', 'image': 'swebench/example:latest'}


if __name__ == '__main__':
    unittest.main()


class SourcePatch(unittest.TestCase):
    @staticmethod
    def block(path, new=None, mode=''):
        new = new or path
        return (f'diff --git a/{path} b/{new}\n{mode}--- a/{path}\n+++ b/{new}\n@@ -1 +1 @@\n-a\n+b\n')

    def test_test_file_blocks_are_dropped_and_source_kept(self):
        patch = ''.join(self.block(p) for p in [
            'pkg/core.py', 'tests/test_core.py', 'pkg/conftest.py', 'sympy/testing/runtests.py', 'django/test/client.py',
            'testing/acceptance.py', 'lib/matplotlib/tests/test_axes.py', 'src/x_test.py', 'src/pytest_plugin.py'])
        kept = [line.split(' b/')[-1] for line in runner.source_patch(patch).splitlines() if line.startswith('diff --git')]
        self.assertEqual(kept, ['pkg/core.py', 'sympy/testing/runtests.py', 'django/test/client.py', 'src/pytest_plugin.py'])
        self.assertEqual(runner.source_patch(''), '')

    def test_renamed_and_quoted_test_paths_are_dropped(self):
        renamed = self.block('tests/helper.py', new='pkg/helper.py')
        quoted = 'diff --git "a/pkg/test_\\303\\251.py" "b/pkg/test_\\303\\251.py"\n--- x\n+++ y\n@@ -1 +1 @@\n-a\n+b\n'
        spaced = self.block('pkg/my file.py')
        self.assertEqual(runner.source_patch(renamed + quoted + spaced), spaced)
