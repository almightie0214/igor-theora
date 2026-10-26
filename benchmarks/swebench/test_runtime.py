"""Exercise container lifecycle and credential preservation without Docker or models."""

import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import runner
from credentials import CredentialStore, auth_files


DIGEST = 'swebench/example@sha256:' + 'c' * 64
SOLVER = 'sha256:' + 'd' * 64


class DockerFixture:
    def __init__(self, *, timeout=False, auth_failure=False, stop_failure=False, remains_running=False,
                 missing_result=False, create_failure=False, stage_failure=False):
        self.timeout, self.auth_failure, self.stop_failure = timeout, auth_failure, stop_failure
        self.remains_running = remains_running
        self.missing_result, self.create_failure, self.stage_failure = missing_result, create_failure, stage_failure
        self.calls, self.seeds = [], []
        self.starts = 0
        self.running = False
        self.instance, self.auth = {}, {}

    def docker(self, *args, **_kwargs):
        self.calls.append(args)
        if args[0] == 'pull':
            return ''
        if args[:2] == ('image', 'inspect'):
            return json.dumps([{'RepoDigests': [DIGEST]}])
        if args[0] == 'create':
            if self.create_failure:
                raise RuntimeError('create failed')
            self.container = args[args.index('--name') + 1]
            return self.container
        if args[0] == 'stop':
            if self.stop_failure:
                raise RuntimeError('daemon unreachable')
            self.running = self.remains_running
            return self.container
        if args[0] == 'inspect':
            return 'true' if self.running else 'false'
        if args[0] == 'rm':
            return self.container
        if args[0] != 'cp':
            raise AssertionError(args)
        source, destination = args[1:]
        if isinstance(source, Path):
            if source.name == 'theora-bench':
                if self.stage_failure:
                    raise RuntimeError('staging failed')
                self.instance = json.loads((source / 'input.json').read_text())
                self.seeds.append(json.loads((source / 'auth/codex-auth.json').read_text())['refresh_token'])
            else:
                self.auth = {p.name: p.read_bytes() for p in (source / 'config').iterdir()}
        elif ':/root/.theora/config/.' in source:
            if self.running:
                raise AssertionError('Authentication exported before container stopped')
            if self.auth_failure:
                raise RuntimeError('auth copy failed')
            for name, content in self.auth.items():
                (destination / name).write_bytes(content)
        elif ':/opt/theora-bench/out/.' in source:
            if not self.missing_result:
                runner.write_json(destination / 'result.json', {
                    'instance_id': self.instance['instance_id'], 'status': 'done', 'wall_seconds': 1})
                (destination / 'patch.diff').write_text('diff --git a/file b/file\n')
        else:
            raise AssertionError(args)
        return ''

    def start(self, args, **_kwargs):
        if args[:3] != ['docker', 'start', '-a']:
            raise AssertionError(args)
        self.starts += 1
        self.running = True
        data = json.loads(self.auth['codex-auth.json'])
        data['refresh_token'] = f'rotated-{self.starts}'
        self.auth['codex-auth.json'] = json.dumps(data).encode()
        if self.timeout:
            raise subprocess.TimeoutExpired(args, 240)
        return subprocess.CompletedProcess(args, 0)


class ContainerRuntime(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.auth = self.root / 'credentials'
        self.auth.mkdir()
        runner.write_json(self.auth / 'codex-auth.json', {'provider': 'codex', 'refresh_token': 'original'})
        self.binary = self.root / 'binary'
        self.binary.write_bytes(b'fixture')
        self.settings = self.root / 'settings.json'
        self.settings.write_text('{"roles": {}}')

    def prepared(self, count=2):
        path = self.root / 'prepared'
        path.mkdir()
        rows = [{'instance_id': f'sympy__sympy-{n}', 'repo': 'sympy/sympy', 'base_commit': 'a' * 40,
                 'problem_statement': 'Fix it', 'image': 'swebench/example:latest'} for n in range(count)]
        (path / 'eval-dataset.jsonl').write_text(''.join(json.dumps(row) + '\n' for row in rows))
        runner.write_json(path / 'manifest.json', {
            'dataset': 'SWE-bench/SWE-bench_Verified', 'revision': 'b' * 40, 'source': 'huggingface',
            'instances': rows, 'instance_ids': [row['instance_id'] for row in rows],
            'eval_dataset_sha256': runner.sha256(path / 'eval-dataset.jsonl')})
        runner.write_json(path / 'solver-images.json', {'revision': 'b' * 40, 'images': [
            {'instance_id': row['instance_id'], 'official_image': DIGEST, 'solver_image': SOLVER} for row in rows]})
        return path

    def run_suite(self, fixture, count=2):
        with patch.object(runner, 'docker', side_effect=fixture.docker), \
                patch.object(runner, 'solver_image_present', return_value=True), \
                patch.object(runner.subprocess, 'run', side_effect=fixture.start):
            return runner.run_suite(self.prepared(count), self.root / 'results', self.binary,
                                    self.settings, self.auth, 60, 'trial')

    def test_rotated_login_seeds_next_problem_and_survives_suite(self):
        fixture = DockerFixture()
        results = self.run_suite(fixture)
        self.assertEqual(fixture.seeds, ['original', 'rotated-1'])
        self.assertEqual(json.loads((self.auth / 'codex-auth.json').read_text())['refresh_token'], 'rotated-2')
        self.assertFalse((self.auth / '.benchmark-lock.json').exists())
        self.assertEqual([row['status'] for row in results['instances']], ['done', 'done'])
        creates = [call for call in fixture.calls if call[0] == 'create']
        removals = [call for call in fixture.calls if call[0] == 'rm']
        self.assertEqual(len(removals), 2)
        self.assertEqual({c[-1] for c in removals}, {c[c.index('--name') + 1] for c in creates})
        self.assertTrue(all(SOLVER in call for call in creates))
        self.assertTrue(all('activate testbed && export PATH=/opt/theora-tools/bin:$PATH' in c[-1] for c in creates))
        self.assertNotIn('rotated-', (self.root / 'results/run.json').read_text())
        self.assertFalse(list((self.root / 'results').rglob('*auth*.json')))

    def test_timeout_cannot_submit_copied_done_patch(self):
        fixture = DockerFixture(timeout=True)
        results = self.run_suite(fixture, 1)
        self.assertEqual(results['instances'][0]['status'], 'timeout')
        prediction = json.loads((self.root / 'results/predictions.jsonl').read_text())
        self.assertEqual(prediction['model_patch'], '')
        self.assertEqual(fixture.starts, 1)
        self.assertEqual(len([c for c in fixture.calls if c[0] == 'rm']), 1)

    def test_auth_export_failure_retains_container_and_stops_remaining_tasks(self):
        fixture = DockerFixture(auth_failure=True)
        results = self.run_suite(fixture)
        self.assertEqual(fixture.starts, 1)
        self.assertEqual(len(results['instances']), 2)
        self.assertEqual([row['status'] for row in results['instances']], ['error', 'error'])
        self.assertEqual([row['solver_image_id'] for row in results['instances']], [SOLVER, SOLVER])
        self.assertFalse(any(c[0] == 'rm' for c in fixture.calls))
        self.assertEqual(json.loads((self.auth / '.benchmark-lock.json').read_text())['container'], fixture.container)
        with self.assertRaises(ValueError):
            with CredentialStore(self.auth):
                self.fail('The blocked store was reused')
        self.assertEqual(json.loads((self.auth / 'codex-auth.json').read_text())['refresh_token'], 'original')

    def test_failed_stop_never_snapshots_live_credentials(self):
        fixture = DockerFixture(stop_failure=True)
        self.run_suite(fixture, 1)
        self.assertFalse(any(c[0] == 'cp' and ':/root/.theora/config/.' in str(c[1]) for c in fixture.calls))
        self.assertFalse(any(c[0] == 'rm' for c in fixture.calls))
        self.assertTrue((self.auth / '.benchmark-lock.json').exists())

    def test_running_inspection_prevents_export_even_when_stop_command_succeeds(self):
        fixture = DockerFixture(remains_running=True)
        self.run_suite(fixture, 1)
        self.assertTrue(any(c[0] == 'inspect' for c in fixture.calls))
        self.assertFalse(any(c[0] == 'cp' and ':/root/.theora/config/.' in str(c[1]) for c in fixture.calls))
        self.assertFalse(any(c[0] == 'rm' for c in fixture.calls))

    def test_changed_host_login_is_not_overwritten_by_container(self):
        fixture = DockerFixture()
        start = fixture.start

        def replace_login(*args, **kwargs):
            result = start(*args, **kwargs)
            runner.write_json(self.auth / 'codex-auth.json', {'provider': 'codex', 'refresh_token': 'new-owner-login'})
            return result

        fixture.start = replace_login
        self.run_suite(fixture)
        self.assertEqual(fixture.starts, 1)
        self.assertFalse(any(c[0] == 'rm' for c in fixture.calls))
        self.assertEqual(json.loads((self.auth / 'codex-auth.json').read_text())['refresh_token'], 'new-owner-login')

    def test_missing_result_is_error_and_credentials_are_still_saved(self):
        fixture = DockerFixture(missing_result=True)
        results = self.run_suite(fixture, 1)
        self.assertEqual(results['instances'][0]['status'], 'error')
        self.assertIn('no result', results['instances'][0]['error'])
        self.assertFalse((self.auth / '.benchmark-lock.json').exists())

    def test_failures_before_start_clean_only_created_containers(self):
        for failure, expected_removals in [('create_failure', 0), ('stage_failure', 1)]:
            with self.subTest(failure=failure):
                fixture = DockerFixture(**{failure: True})
                output = self.root / failure
                row = {'instance_id': 'sympy__sympy-1', 'repo': 'sympy/sympy', 'base_commit': 'a' * 40,
                       'problem_statement': 'Fix it', 'image': DIGEST, 'solver_image': SOLVER}
                with CredentialStore(self.auth) as credentials, \
                        patch.object(runner, 'docker', side_effect=fixture.docker), \
                        patch.object(runner, 'solver_image_present', return_value=True):
                    with self.assertRaises(RuntimeError):
                        runner.run_instance(row, output, self.binary, {}, credentials, 60)
                self.assertEqual(fixture.starts, 0)
                self.assertEqual(len([c for c in fixture.calls if c[0] == 'rm']), expected_removals)
                self.assertFalse((self.auth / '.benchmark-lock.json').exists())

    def test_active_home_and_concurrent_benchmark_auth_are_rejected(self):
        active = self.root / '.theora/config'
        active.mkdir(parents=True)
        (active / 'codex-auth.json').write_text('{}')
        with patch('credentials.Path.home', return_value=self.root):
            with self.assertRaises(ValueError):
                auth_files(active)
        with CredentialStore(self.auth):
            with self.assertRaises(ValueError):
                with CredentialStore(self.auth):
                    self.fail('Concurrent ownership accepted')


if __name__ == '__main__':
    unittest.main()
