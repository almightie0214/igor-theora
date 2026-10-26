"""Prepare, run, and independently grade a fixed SWE-bench experiment."""

import argparse
from collections import Counter, defaultdict
from datetime import datetime, timezone
import importlib.metadata
import json
import os
from pathlib import Path
import statistics
import subprocess
import sys
import tempfile
import uuid

from dataset import DEFAULT_DATASET, prepare
from runner import auth_files, docker, run_suite, write_json


SWE_COMMIT = '02e7a74ffd0b707aab73d203fe87bdc7c76afc8e'


def harness_info():
    distribution = importlib.metadata.distribution('swebench')
    source = json.loads(distribution.read_text('direct_url.json') or '{}')
    commit = source.get('vcs_info', {}).get('commit_id')
    if commit != SWE_COMMIT:
        raise RuntimeError('Install the pinned benchmarks/swebench/requirements.txt in this Python environment')
    return {'version': distribution.version, 'commit': commit}


def check_binary(path):
    with Path(path).open('rb') as stream:
        header = stream.read(20)
    if len(header) != 20 or header[:6] != b'\x7fELF\x02\x01' or header[18:20] != b'\x3e\x00':
        raise ValueError('--theora must be a Linux amd64 ELF binary; use the build command')


def check_settings(path, directory):
    settings = json.loads(Path(path).read_text(encoding='utf-8-sig'))
    if not isinstance(settings, dict) or not isinstance(settings.get('roles'), dict):
        raise ValueError('--settings must contain the shared Theora roles configuration')
    providers = set()
    for role, entries in settings['roles'].items():
        for entry in entries if isinstance(entries, list) else [entries]:
            if not isinstance(entry, dict) or not entry.get('provider') or not entry.get('model'):
                raise ValueError(f'Specify provider and model for role {role}')
            providers.add(entry['provider'])
    names = [path.name for path in auth_files(directory)]
    lock = Path(directory) / '.benchmark-lock.json'
    if lock.exists() or lock.is_symlink():
        raise ValueError(f'Benchmark auth store is locked; inspect {lock} before reuse')
    for provider in providers:
        if not any(name.startswith(provider + '-auth') for name in names):
            raise ValueError(f'Authentication file missing for provider {provider}')


def doctor(args):
    checks = [
        ('Docker Linux daemon', lambda: require_linux_docker()),
        ('Linux amd64 Theora binary', lambda: check_binary(args.theora)),
        ('Role settings and authentication files', lambda: check_settings(args.settings, args.auth_dir)),
        ('Pinned SWE-bench evaluator', harness_info),
    ]
    failed = False
    for name, check in checks:
        try:
            check()
            print(f'OK    {name}')
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError,
                importlib.metadata.PackageNotFoundError) as error:
            failed = True
            print(f'FAIL  {name}: {error}')
    print('Doctor makes no model requests and does not run benchmark tasks.')
    return 1 if failed else 0


def require_linux_docker():
    if docker('info', '--format', '{{.OSType}}', timeout=30) != 'linux':
        raise RuntimeError('Select Linux containers in Docker Desktop')


def build(args):
    source, output = args.source.resolve(), args.out.resolve()
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='theora-build-', dir=output.parent) as folder:
        destination = Path(folder) / 'theora'
        environment = dict(os.environ, GOOS='linux', GOARCH='amd64', CGO_ENABLED='0')
        subprocess.run(['go', 'build', '-trimpath', '-o', str(destination), './cmd/theora'],
                       cwd=source, env=environment, check=True)
        check_binary(destination)
        os.replace(destination, output)
    print(output)


def prepare_images(prepared):
    from environment import ensure_solver_image, solver_image_present
    from runner import pin_image, read_image_pins, read_prepared

    prepared = prepared.resolve()
    require_linux_docker()
    manifest, _ = read_prepared(prepared)
    pins = read_image_pins(prepared, manifest)
    logs = prepared / 'image-logs'
    logs.mkdir(exist_ok=True)
    for instance in manifest['instances']:
        identifier = instance['instance_id']
        if identifier in pins and solver_image_present(pins[identifier]['solver_image']):
            print(f"Keeping {identifier}", flush=True)
            continue
        print(f"Preparing {identifier}", flush=True)
        digest = pins[identifier]['official_image'] if identifier in pins else pin_image(instance['image'])
        solver_image = ensure_solver_image(digest, logs / (identifier + '.log'))
        pins[identifier] = {'instance_id': identifier, 'official_image': digest, 'solver_image': solver_image}
        images = [pins[key] for key in manifest['instance_ids'] if key in pins]
        write_json(prepared / 'solver-images.json', {'revision': manifest['revision'], 'images': images})
    print('Solver images prepared; no model requests were made.')


def evaluate(run, workers=1):
    run = run.resolve()
    if workers < 1:
        raise ValueError('workers must be positive')
    version = harness_info()
    require_linux_docker()
    for name in ('run.json', 'predictions.jsonl', 'eval-dataset.jsonl'):
        if not (run / name).is_file():
            raise ValueError(f'Incomplete experiment: missing {name}')
    identifier = 'theora-' + datetime.now(timezone.utc).strftime('%Y%m%dT%H%M%SZ-') + uuid.uuid4().hex[:8]
    command = [sys.executable, '-X', 'utf8', str(Path(__file__).with_name('evaluate_entry.py')),
               '--dataset_name', str(run / 'eval-dataset.jsonl'),
               '--predictions_path', str(run / 'predictions.jsonl'),
               '--run_id', identifier, '--max_workers', str(workers)]
    report_path = Path('logs/evaluation') / identifier / 'results.json'
    evaluation = {'run_id': identifier, 'harness': version, 'status': 'running',
                  'exit_code': None, 'report': report_path.as_posix()}
    write_json(run / 'evaluation.json', evaluation)
    report(run, quiet=True)
    try:
        completed = subprocess.run(command, cwd=run)
    except BaseException as error:
        evaluation['status'] = 'interrupted' if isinstance(error, KeyboardInterrupt) else 'failed'
        write_json(run / 'evaluation.json', evaluation)
        report(run, quiet=True)
        raise
    success = completed.returncode == 0 and (run / report_path).is_file()
    evaluation.update(exit_code=completed.returncode, status='complete' if success else 'failed')
    write_json(run / 'evaluation.json', evaluation)
    report(run, quiet=not success)
    if not success:
        raise RuntimeError('Official evaluation did not finish; inspect evaluation.json and logs')


def report(run, quiet=False):
    run = run.resolve()
    metadata = json.loads((run / 'run.json').read_text(encoding='utf-8'))
    rows = metadata['instances']
    summary = {'label': metadata['label'], 'selected': len(rows),
               'solver_statuses': dict(Counter(row['status'] for row in rows)),
               'resolved': None, 'resolved_percent': None}
    times = [row['wall_seconds'] for row in rows if 'wall_seconds' in row]
    if times:
        summary['median_solver_seconds'] = statistics.median(times)
    usage = defaultdict(lambda: {'input_tokens': 0, 'cached_input_tokens': 0, 'output_tokens': 0})
    for row in rows:
        path = run / row['instance_id'] / 'runs.json'
        if path.is_file():
            for event in json.loads(path.read_text(encoding='utf-8')):
                tokens = sum(event.get(key) or 0 for key in ('input_tokens', 'cached_input_tokens', 'output_tokens'))
                if not event.get('model') and not tokens:  # stage rows without a model call (gate, merge)
                    continue
                bucket = usage[event.get('model') or 'unspecified']  # failed requests may carry usage but no model
                for key in bucket:
                    bucket[key] += event.get(key) or 0
    summary['usage_by_model'] = dict(usage)
    for bucket in summary['usage_by_model'].values():
        bucket['uncached_input_tokens'] = max(0, bucket['input_tokens'] - bucket['cached_input_tokens'])
    evaluation_path = run / 'evaluation.json'
    if evaluation_path.exists():
        evaluation = json.loads(evaluation_path.read_text(encoding='utf-8'))
        path = run / evaluation['report']
        if evaluation.get('status') == 'complete' and evaluation['exit_code'] == 0 and path.is_file():
            official = json.loads(path.read_text(encoding='utf-8'))
            summary['resolved'] = official['resolved_instances']
            summary['resolved_percent'] = 100 * summary['resolved'] / len(rows) if rows else 0
            summary['official'] = official
    write_json(run / 'summary.json', summary)
    if not quiet:
        print(json.dumps(summary, ensure_ascii=False, indent=2))
    return summary


def parser():
    cli = argparse.ArgumentParser(description=__doc__)
    commands = cli.add_subparsers(dest='command', required=True)
    compile_command = commands.add_parser('build', help='Cross-compile the current Theora source for the solver container')
    compile_command.add_argument('--source', type=Path, default=Path(__file__).resolve().parents[2])
    compile_command.add_argument('--out', type=Path, required=True)
    preparation = commands.add_parser('prepare', help='Freeze problems without calling a model')
    preparation.add_argument('--out', type=Path, required=True)
    preparation.add_argument('--dataset', default=DEFAULT_DATASET)
    preparation.add_argument('--revision')
    preparation.add_argument('--count', type=int, default=1)
    preparation.add_argument('--seed', type=int, default=17)
    preparation.add_argument('--instances', nargs='+')
    preparation.add_argument('--rows-file', type=Path)
    images = commands.add_parser('images', help='Cache compatible solver images without model calls')
    images.add_argument('--prepared', type=Path, required=True)
    for name in ('doctor', 'run'):
        command = commands.add_parser(name)
        command.add_argument('--theora', type=Path, required=True)
        command.add_argument('--settings', type=Path, required=True)
        command.add_argument('--auth-dir', type=Path, required=True)
        if name == 'run':
            command.add_argument('--prepared', type=Path, required=True)
            command.add_argument('--out', type=Path, required=True)
            command.add_argument('--label', required=True)
            command.add_argument('--timeout', type=int, default=1800)
            command.add_argument('--evaluate', action='store_true')
    evaluation = commands.add_parser('evaluate', help='Grade final patches in fresh official containers')
    evaluation.add_argument('--run', type=Path, required=True)
    evaluation.add_argument('--workers', type=int, default=1)
    reporting = commands.add_parser('report', help='Show completion separately from official resolution')
    reporting.add_argument('--run', type=Path, required=True)
    return cli


def main():
    args = parser().parse_args()
    try:
        if args.command == 'build':
            build(args)
        elif args.command == 'prepare':
            manifest = prepare(args.out, dataset=args.dataset, revision=args.revision, count=args.count,
                               seed=args.seed, instances=args.instances, rows_file=args.rows_file)
            print(json.dumps({key: manifest[key] for key in ('dataset', 'revision', 'instance_ids')}, indent=2))
        elif args.command == 'doctor':
            return doctor(args)
        elif args.command == 'images':
            prepare_images(args.prepared)
        elif args.command == 'run':
            if doctor(args):
                return 1
            if not (Path(args.prepared) / 'solver-images.json').exists():
                prepare_images(args.prepared)
            run_suite(args.prepared, args.out, args.theora, args.settings, args.auth_dir, args.timeout, args.label)
            if args.evaluate:
                evaluate(args.out)
            else:
                report(args.out)
        elif args.command == 'evaluate':
            evaluate(args.run, args.workers)
        else:
            report(args.run)
    except (OSError, ValueError, RuntimeError, subprocess.SubprocessError,
            importlib.metadata.PackageNotFoundError) as error:
        print(f'Error: {error}', file=sys.stderr)
        return 1
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
