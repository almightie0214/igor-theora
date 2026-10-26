"""Import a small, explicit set of regular files from a stopped container."""

from contextlib import contextmanager
from pathlib import Path
import shutil
import stat
import tempfile


ARTIFACTS = {
    'result.json', 'patch.diff', 'effective-settings.json', 'engine.log',
    'runs.json', 'judge_usage.json', 'events.jsonl',
}


@contextmanager
def container_files(docker, container, source, names, required=()):
    # Docker preserves links. Never import them into a directory the host uses.
    with tempfile.TemporaryDirectory(prefix='theora-container-files-') as folder:
        staging = Path(folder)
        docker('cp', f'{container}:{source}/.', staging)
        selected = {}
        for name in names:
            if Path(name).name != name or name in {'.', '..'}:
                raise ValueError('Container file names must be flat')
            path = staging / name
            try:
                metadata = path.lstat()
            except FileNotFoundError:
                continue
            if not stat.S_ISREG(metadata.st_mode) or metadata.st_nlink != 1:
                raise ValueError(f'Container file must be a regular, unlinked file: {name}')
            selected[name] = path
        missing = set(required) - selected.keys()
        if missing:
            raise ValueError('Container is missing required files: ' + ', '.join(sorted(missing)))
        yield selected


def collect_artifacts(docker, container, output):
    with container_files(docker, container, '/opt/theora-bench/out', ARTIFACTS) as files:
        for name, source in files.items():
            with source.open('rb') as incoming, (output / name).open('xb') as outgoing:
                shutil.copyfileobj(incoming, outgoing)
