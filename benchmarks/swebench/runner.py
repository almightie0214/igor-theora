"""Run isolated solver containers and retain every selected problem in the results."""

import hashlib
import json
import math
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time
import uuid

from dataset import validate_instance
from container_io import collect_artifacts
from credentials import AuthStateError, CredentialStore, auth_files, fingerprints
from environment import solver_image_present


def sha256(path):
    digest = hashlib.sha256()
    with Path(path).open('rb') as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b''):
            digest.update(block)
    return digest.hexdigest()


def write_json(path, value):
    Path(path).write_text(json.dumps(value, indent=2, ensure_ascii=False) + '\n', encoding='utf-8')


def docker(*arguments, timeout=120, check=True):
    result = subprocess.run(['docker', *map(str, arguments)], capture_output=True,
                            text=True, encoding='utf-8', errors='replace', timeout=timeout)
    if check and result.returncode:
        raise RuntimeError(f'docker {arguments[0]} failed: {result.stderr[-2000:]}')
    return result.stdout.strip()


def pin_image(image):
    docker('pull', '--platform', 'linux/amd64', image, timeout=900)
    if '@sha256:' in image:
        return image
    inspected = json.loads(docker('image', 'inspect', image))[0]
    digests = inspected.get('RepoDigests') or []
    repository = image.partition(':')[0].removeprefix('docker.io/')
    for digest in digests:
        if (isinstance(digest, str) and digest.partition('@')[0].removeprefix('docker.io/') == repository
                and re.fullmatch(r'.+@sha256:[0-9a-f]{64}', digest)):
            return digest
    raise RuntimeError('Pulled image has no immutable digest for the requested repository')


# Test layouts of the benchmark repositories: a `tests` directory at any depth (django/tests,
# sympy/*/tests, lib/matplotlib/tests, sklearn/*/tests, astropy/*/tests, sphinx/tests), pytest's
# top-level `testing/`, and test-named files. Library packages such as django/test or
# sympy/testing are source and stay in the submission.
TEST_PATH = re.compile(r'(^|/)tests/|^(test|testing)/|(^|/)(test_[^/]*|[^/]*_test|conftest)\.py$')
DIFF_HEADER = re.compile(r'^diff --git (?:"a/((?:[^"\\]|\\.)*)"|a/(.*?)) (?:"b/((?:[^"\\]|\\.)*)"|b/(.*))$')


def diff_paths(header):
    """Old and new path of a `diff --git` header, with Git's quoting removed."""
    match = DIFF_HEADER.match(header)
    if match is None:
        return ()
    old = match.group(1) or match.group(2) or ''
    new = match.group(3) or match.group(4) or ''
    return tuple(path.replace('\\"', '"').replace('\\\\', '\\') for path in (old, new))


def source_patch(patch):
    """Drop test-file blocks from a unified diff before official grading.

    The evaluator applies its own hidden test patch on top of ours; a block that edits the same
    test file can make that patch fail to apply, which grades a correct fix as unresolved.
    The full patch stays in patch.diff for the record; this is applied to every problem alike.
    """
    blocks = re.split(r'(?m)^(?=diff --git )', patch)
    kept = [block for block in blocks if block and not (
        block.startswith('diff --git ')
        and any(TEST_PATH.search(path) for path in diff_paths(block.split('\n', 1)[0])))]
    return ''.join(kept)


def stage_inputs(directory, instance, binary, settings, auth_dir):
    directory.mkdir(parents=True)
    write_json(directory / 'input.json', validate_instance(instance))
    write_json(directory / 'settings.json', settings)
    shutil.copyfile(binary, directory / 'theora')
    (directory / 'theora').chmod(0o755)
    shutil.copyfile(Path(__file__).with_name('solve.py'), directory / 'solve.py')
    (directory / 'auth').mkdir(mode=0o700)
    for source in auth_files(auth_dir):
        destination = directory / 'auth' / source.name
        shutil.copyfile(source, destination)
        destination.chmod(0o600)


def validate_result(result, instance_id):
    if not isinstance(result, dict) or result.get('instance_id') != instance_id:
        raise ValueError('Solver result does not identify the selected instance')
    status = result.get('status')
    if not isinstance(status, str) or status not in {'done', 'timeout', 'engine_exit', 'error'}:
        raise ValueError('Solver returned an unknown status')
    if 'wall_seconds' in result:
        value = result['wall_seconds']
        try:
            valid = type(value) in (int, float) and math.isfinite(value) and value >= 0
        except OverflowError:
            valid = False
        if not valid:
            raise ValueError('Solver returned an invalid wall time')
    return result


def stop_and_save_auth(container, credentials):
    try:
        docker('stop', '--time', '15', container)
        if docker('inspect', '--format', '{{.State.Running}}', container) != 'false':
            raise RuntimeError('Container still running after stop')
        credentials.save(docker)
    except (Exception, KeyboardInterrupt) as error:
        credentials.container = container
        raise AuthStateError(
            f'Authentication was not saved ({type(error).__name__}); container {container} '
            'and the benchmark auth lock are retained. Inspect them before reusing this login.'
        ) from error


def run_instance(instance, output, binary, settings, credentials, timeout):
    output.mkdir()
    container = 'theora-swe-' + uuid.uuid4().hex[:16]
    created = False
    started = time.monotonic()
    digest = None
    try:
        digest = pin_image(instance['image'])
        solver_image_id = instance['solver_image']
        if not solver_image_present(solver_image_id):
            raise RuntimeError(f'Prepared solver image {solver_image_id} is missing; run `bench.py images` again')
        command = ('source /opt/miniconda3/bin/activate testbed && '
                   'export PATH=/opt/theora-tools/bin:$PATH && '
                   'exec /opt/miniconda3/bin/python /opt/theora-bench/solve.py '
                   '--input /opt/theora-bench/input.json --output /opt/theora-bench/out '
                   f'--timeout {int(timeout)}')
        docker('create', '--platform', 'linux/amd64', '--name', container,
               '--env', 'THEORA_SWEBENCH_CONTAINER=1', '--entrypoint', '/bin/bash',
               solver_image_id, '-c', command)
        created = True
        with tempfile.TemporaryDirectory(prefix='theora-swe-') as folder:
            staged = Path(folder) / 'theora-bench'
            stage_inputs(staged, instance, binary, settings, credentials.directory)
            docker('cp', staged, f'{container}:/opt/')
            # Seed home before startup, so an early solver failure still has retrievable auth.
            home = Path(folder) / '.theora'
            shutil.copytree(staged / 'auth', home / 'config')
            docker('cp', home, f'{container}:/root/')
            seed = fingerprints(auth_files(staged / 'auth'))
        timed_out = False
        with (output / 'container.log').open('w', encoding='utf-8') as log:
            try:
                credentials.begin(container, seed)
                subprocess.run(['docker', 'start', '-a', container],
                               stdout=log, stderr=subprocess.STDOUT,
                               timeout=timeout + 180)
            except subprocess.TimeoutExpired:
                timed_out = True
            finally:
                if credentials.container == container:
                    stop_and_save_auth(container, credentials)
        collect_artifacts(docker, container, output)
        path = output / 'result.json'
        if path.exists():
            result = validate_result(json.loads(path.read_text(encoding='utf-8')), instance['instance_id'])
        else:
            status = 'timeout' if timed_out else 'error'
            result = {'instance_id': instance['instance_id'], 'status': status,
                      'error': 'Solver produced no result; see container.log'}
        if timed_out:
            result['status'] = 'timeout'
        result.update(image_digest=digest, solver_image_id=solver_image_id,
                      container_wall_seconds=time.monotonic() - started)
        write_json(path, result)
        return result
    finally:
        if created and credentials.container != container:
            docker('rm', '-f', container, check=False)


def read_prepared(directory):
    manifest = json.loads((directory / 'manifest.json').read_text(encoding='utf-8'))
    evaluation = directory / 'eval-dataset.jsonl'
    if sha256(evaluation) != manifest.get('eval_dataset_sha256'):
        raise ValueError('Prepared evaluation data changed; prepare a new set')
    rows = [json.loads(line) for line in evaluation.read_text(encoding='utf-8').splitlines() if line]
    instances = [validate_instance(row) for row in rows]
    if instances != manifest.get('instances'):
        raise ValueError('Manifest and evaluation inputs disagree')
    if [row['instance_id'] for row in rows] != manifest.get('instance_ids'):
        raise ValueError('Prepared problem order changed')
    return manifest, rows


def read_image_pins(prepared, manifest, require_complete=False):
    path = Path(prepared) / 'solver-images.json'
    if not path.exists():
        if require_complete:
            raise ValueError('Prepare all solver images before running benchmark tasks')
        return {}
    document = json.loads(path.read_text(encoding='utf-8'))
    if not isinstance(document, dict) or document.get('revision') != manifest['revision']:
        raise ValueError('Prepared images do not match the dataset revision')
    images = document.get('images')
    if not isinstance(images, list):
        raise ValueError('Prepared image mapping must be a list')
    selected = set(manifest['instance_ids'])
    result = {}
    for entry in images:
        if not isinstance(entry, dict):
            raise ValueError('Invalid prepared image entry')
        identifier = entry.get('instance_id')
        if not isinstance(identifier, str) or identifier not in selected or identifier in result:
            raise ValueError('Prepared images contain an unknown or duplicate instance')
        digest, solver = entry.get('official_image'), entry.get('solver_image')
        if not isinstance(digest, str) or not re.fullmatch(
                r'(?:docker\.io/)?swebench/[a-z0-9][a-z0-9._-]*@sha256:[0-9a-f]{64}', digest):
            raise ValueError('Prepared evaluation image must be an official immutable digest')
        if not isinstance(solver, str) or not re.fullmatch(r'sha256:[0-9a-f]{64}', solver):
            raise ValueError('Prepared solver image must be an immutable image ID')
        result[identifier] = entry
    if require_complete and set(result) != selected:
        raise ValueError('Prepare all solver images before running benchmark tasks')
    return result


def run_suite(prepared, output, binary, settings_path, auth_dir, timeout, label):
    prepared, output = Path(prepared), Path(output)
    if timeout <= 0 or re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9_.-]{0,79}', label) is None:
        raise ValueError('Use a positive timeout and a simple experiment label (letters, digits, ._-).')
    manifest, rows = read_prepared(prepared)
    pins = read_image_pins(prepared, manifest, require_complete=True)
    manifest['instances'] = [{**instance, 'image': pins[instance['instance_id']]['official_image'],
                              'solver_image': pins[instance['instance_id']]['solver_image']}
                             for instance in manifest['instances']]
    for row in rows:
        row['image'] = pins[row['instance_id']]['official_image']
    settings = json.loads(Path(settings_path).read_text(encoding='utf-8-sig'))
    if not isinstance(settings, dict):
        raise ValueError('Settings must be a JSON object')
    metadata = {'label': label, 'dataset': manifest['dataset'], 'revision': manifest['revision'],
                'source': manifest['source'], 'theora_sha256': sha256(binary),
                'settings_sha256': sha256(settings_path), 'timeout_seconds': timeout,
                'prepared_manifest_sha256': sha256(prepared / 'manifest.json'), 'instances': []}
    if Path(auth_dir).resolve().is_relative_to(output.resolve()):
        raise ValueError('Keep the benchmark auth store outside experiment results')
    with CredentialStore(auth_dir) as credentials:
        output.mkdir(parents=True, exist_ok=False)
        write_json(output / 'run.json', metadata)
        return _run_instances(output, binary, settings, timeout, label, manifest, rows, metadata, credentials)


def _run_instances(output, binary, settings, timeout, label, manifest, rows, metadata, credentials):
    auth_blocker = None
    with (output / 'predictions.jsonl').open('w', encoding='utf-8') as predictions:
        for instance, evaluation in zip(manifest['instances'], rows):
            target = output / instance['instance_id']
            print(f"Running {instance['instance_id']}", flush=True)
            patch = ''
            try:
                if auth_blocker:
                    raise AuthStateError('Not run because an earlier task could not save authentication')
                result = run_instance(instance, target, binary, settings, credentials, timeout)
                patch_file = target / 'patch.diff'
                if result['status'] == 'done' and patch_file.exists():
                    patch = source_patch(patch_file.read_text(encoding='utf-8'))
                    (target / 'patch.submitted.diff').write_text(patch, encoding='utf-8', newline='')
            except (OSError, ValueError, RuntimeError, subprocess.SubprocessError) as error:
                if isinstance(error, AuthStateError):
                    auth_blocker = str(error)
                target.mkdir(exist_ok=True)
                result = {'instance_id': instance['instance_id'], 'status': 'error', 'error': str(error),
                          'image_digest': instance['image'], 'solver_image_id': instance.get('solver_image')}
                write_json(target / 'result.json', result)
            predictions.write(json.dumps({'instance_id': instance['instance_id'],
                                          'model_name_or_path': label, 'model_patch': patch}) + '\n')
            predictions.flush()
            if result.get('image_digest'):
                evaluation['image'] = result['image_digest']
            metadata['instances'].append(result)
            write_json(output / 'run.json', metadata)
            print(f"  {result['status']}", flush=True)
    with (output / 'eval-dataset.jsonl').open('w', encoding='utf-8') as stream:
        for row in rows:
            stream.write(json.dumps(row, ensure_ascii=False) + '\n')
    return metadata
