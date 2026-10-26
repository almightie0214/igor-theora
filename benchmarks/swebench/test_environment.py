"""Solver-image preparation without a Docker daemon or model calls."""

import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import environment


class SolverEnvironment(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.base = 'swebench/example@sha256:' + 'a' * 64
        self.image_id = 'sha256:' + 'b' * 64

    def inspected(self, base=None, **changes):
        image = {'Id': self.image_id, 'Os': 'linux', 'Architecture': 'amd64',
                 'Config': {'Labels': {'org.theora.swebench.base': base or self.base,
                                       'org.theora.swebench.git': '2.56.0'}}}
        image.update(changes)
        return subprocess.CompletedProcess([], 0, json.dumps([image]), '')

    def test_valid_cached_image_is_reused_by_immutable_id(self):
        log = self.root / 'build.log'
        with patch.object(environment.subprocess, 'run', return_value=self.inspected()) as run:
            actual = environment.ensure_solver_image(self.base, log)
        self.assertEqual(actual, self.image_id)
        self.assertEqual(run.call_count, 1)
        self.assertEqual(run.call_args.args[0][:3], ['docker', 'image', 'inspect'])
        self.assertIn(self.base, log.read_text())
        self.assertIn(self.image_id, log.read_text())

    def test_build_has_only_recipe_context_and_keeps_provenance(self):
        contexts = []

        def execute(argv, **kwargs):
            if argv[1] == 'build':
                context = Path(argv[-1])
                contexts.append(context)
                self.assertEqual([p.name for p in context.iterdir()], ['Dockerfile'])
                self.assertEqual((context / 'Dockerfile').read_bytes(), environment.DOCKERFILE.read_bytes())
                self.assertIn('BASE_IMAGE=' + self.base, argv)
                self.assertIn('linux/amd64', argv)
                kwargs['stdout'].write('build fixture output\n')
                return subprocess.CompletedProcess(argv, 0)
            if contexts:
                return self.inspected()
            return subprocess.CompletedProcess(argv, 1, '', 'No such image')

        with patch.object(environment.subprocess, 'run', side_effect=execute):
            actual = environment.ensure_solver_image(self.base, self.root / 'build.log')
        self.assertEqual(actual, self.image_id)
        self.assertFalse(contexts[0].exists())
        self.assertIn('build fixture output', (self.root / 'build.log').read_text())

    def test_build_failure_is_not_a_successful_cache_entry(self):
        with patch.object(environment.subprocess, 'run', side_effect=[
            subprocess.CompletedProcess([], 1, '', 'No such image'),
            subprocess.CompletedProcess([], 42),
        ]) as run:
            with self.assertRaisesRegex(RuntimeError, '42'):
                environment.ensure_solver_image(self.base, self.root / 'build.log')
        self.assertEqual(run.call_count, 2)

    def test_cache_key_changes_with_base_and_recipe(self):
        other_base = 'swebench/example@sha256:' + 'c' * 64
        altered = self.root / 'Dockerfile'
        altered.write_bytes(environment.DOCKERFILE.read_bytes() + b'\n# Another recipe\n')
        with patch.object(environment.subprocess, 'run', side_effect=[
            self.inspected(), self.inspected(other_base), self.inspected(),
        ]) as run:
            environment.ensure_solver_image(self.base, self.root / 'one.log')
            environment.ensure_solver_image(other_base, self.root / 'two.log')
            with patch.object(environment, 'DOCKERFILE', altered):
                environment.ensure_solver_image(self.base, self.root / 'three.log')
        tags = [call.args[0][-1] for call in run.call_args_list]
        self.assertEqual(len(set(tags)), 3)

    def test_nonofficial_or_mutable_base_is_rejected_before_docker(self):
        with patch.object(environment.subprocess, 'run') as run:
            for value in ['swebench/example:latest', 'other/example@sha256:' + 'a' * 64,
                          '--build-arg=evil', self.base + '\n']:
                with self.subTest(value=value), self.assertRaises(ValueError):
                    environment.ensure_solver_image(value, self.root / 'build.log')
        run.assert_not_called()

    def test_cached_image_requires_expected_platform_and_source(self):
        bad_images = [self.inspected(Architecture='arm64'), self.inspected(Os='windows'),
                      self.inspected(Config={'Labels': {}}), self.inspected(Id='mutable-tag')]
        for value in bad_images:
            with self.subTest(image=value.stdout), patch.object(environment.subprocess, 'run', return_value=value):
                with self.assertRaisesRegex(RuntimeError, 'provenance'):
                    environment.ensure_solver_image(self.base, self.root / 'build.log')


if __name__ == '__main__':
    unittest.main()
