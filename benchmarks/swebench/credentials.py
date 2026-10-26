"""Own and preserve one dedicated benchmark login across disposable containers."""

import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import tempfile

from container_io import container_files


AUTH_PATTERN = re.compile(r'[a-z][a-z0-9-]*-auth(?:-[0-9]+)?\.json')


class AuthStateError(RuntimeError):
    """A container must be retained because its latest credentials are not saved."""


def auth_files(directory):
    directory = Path(directory).resolve()
    active = (Path.home() / '.theora' / 'config').resolve()
    if directory == active or active in directory.parents:
        raise ValueError('Use a dedicated benchmark auth directory with a separate login session, not the active Theora config')
    if not directory.is_dir():
        raise ValueError(f'Authentication directory does not exist: {directory}')
    selected = [path for path in directory.iterdir()
                if AUTH_PATTERN.fullmatch(path.name) or path.name in {'accounts.json', 'judge.json'}]
    for path in selected:
        if path.is_symlink() or not path.is_file() or path.stat().st_nlink != 1:
            raise ValueError(f'Authentication input must be a regular, unlinked file: {path.name}')
    if not any(AUTH_PATTERN.fullmatch(path.name) for path in selected):
        raise ValueError('No provider authentication files found in --auth-dir')
    return sorted(selected)


def fingerprints(files):
    return {path.name: hashlib.sha256(path.read_bytes()).hexdigest() for path in files}


class CredentialStore:
    def __init__(self, directory):
        self.directory = Path(directory).resolve()
        self.lock = self.directory / '.benchmark-lock.json'
        self.container = None
        self.expected = {}

    def __enter__(self):
        files = auth_files(self.directory)
        self.directory.chmod(0o700)
        for path in files:
            path.chmod(0o600)
        try:
            with self.lock.open('x', encoding='utf-8') as stream:
                json.dump({'pid': os.getpid(), 'container': None}, stream)
        except FileExistsError as error:
            raise ValueError('Benchmark auth store is locked; finish or inspect its previous run before reuse') from error
        self.lock.chmod(0o600)
        return self

    def _record(self):
        self.lock.write_text(json.dumps({'pid': os.getpid(), 'container': self.container}) + '\n', encoding='utf-8')

    def begin(self, container, seed):
        self.expected = seed
        if fingerprints(auth_files(self.directory)) != self.expected:
            raise ValueError('Benchmark authentication changed while preparing the container')
        self.container = container
        try:
            self._record()
        except BaseException:
            self.container = None
            raise

    def save(self, docker):
        if self.container is None:
            return
        with container_files(docker, self.container, '/root/.theora/config',
                             self.expected, required=self.expected) as files:
            if fingerprints(auth_files(self.directory)) != self.expected:
                raise ValueError('Benchmark authentication changed during the run; refusing to overwrite it')
            for name, path in files.items():
                try:
                    valid = isinstance(json.loads(path.read_text(encoding='utf-8')), dict)
                except (ValueError, UnicodeError):
                    valid = False
                if not valid:
                    raise ValueError(f'Invalid credential document from container: {name}')
            for name, path in files.items():
                descriptor, temporary = tempfile.mkstemp(prefix='.auth-', dir=self.directory)
                try:
                    with os.fdopen(descriptor, 'wb') as stream, path.open('rb') as incoming:
                        shutil.copyfileobj(incoming, stream)
                        stream.flush()
                        os.fsync(stream.fileno())
                    os.replace(temporary, self.directory / name)
                finally:
                    Path(temporary).unlink(missing_ok=True)
        self.container = None
        self._record()

    def __exit__(self, *_exc):
        # An interrupted/unsaved run keeps its container identity and lock for inspection.
        if self.container is None:
            self.lock.unlink()
