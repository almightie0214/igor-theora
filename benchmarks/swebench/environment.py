"""Cache a solver-only Git layer without changing the official grading image."""

import hashlib
import json
from pathlib import Path
import re
import subprocess
import tempfile


DOCKERFILE = Path(__file__).with_name('Dockerfile')
GIT_VERSION = '2.56.0'


def _image_id(tag, official_digest):
    result = subprocess.run(['docker', 'image', 'inspect', tag], capture_output=True,
                            text=True, encoding='utf-8', errors='replace', timeout=30)
    if result.returncode:
        return None
    try:
        image = json.loads(result.stdout)[0]
        labels = image['Config']['Labels'] or {}
        image_id = image['Id']
        valid = (image['Os'] == 'linux' and image['Architecture'] == 'amd64'
                 and labels.get('org.theora.swebench.base') == official_digest
                 and labels.get('org.theora.swebench.git') == GIT_VERSION
                 and re.fullmatch(r'sha256:[0-9a-f]{64}', image_id))
    except (ValueError, KeyError, IndexError, TypeError):
        valid = False
    if not valid:
        raise RuntimeError('Solver image provenance does not match the requested base, Git or platform')
    return image_id


def solver_image_present(image_id):
    """True when the immutable solver image ID prepared earlier still exists locally."""
    try:
        result = subprocess.run(['docker', 'image', 'inspect', '--format', '{{.Id}}', image_id],
                                capture_output=True, text=True, encoding='utf-8', errors='replace', timeout=30)
    except (OSError, subprocess.SubprocessError):
        return False
    return result.returncode == 0 and result.stdout.strip() == image_id


def ensure_solver_image(official_digest, log_path):
    """Build or reuse a recipe-specific image and return its immutable image ID."""
    if not re.fullmatch(r'(?:docker\.io/)?swebench/[a-z0-9][a-z0-9._-]*@sha256:[0-9a-f]{64}',
                        official_digest):
        raise ValueError('Solver image requires an official SWE-bench repository digest')
    recipe = DOCKERFILE.read_bytes()
    key = hashlib.sha256(official_digest.encode() + b'\0' + recipe).hexdigest()
    tag = 'theora-swebench:solver-' + key
    log_path = Path(log_path)
    log_path.parent.mkdir(parents=True, exist_ok=True)
    with log_path.open('w', encoding='utf-8') as log:
        log.write(f'official_image={official_digest}\nrecipe_sha256={key}\ntag={tag}\n')
        image_id = _image_id(tag, official_digest)
        if image_id is not None:
            log.write('cached_solver_image=' + image_id + '\n')
            return image_id
        log.flush()
        # Sending only this recipe prevents credentials and grading data entering a build context.
        with tempfile.TemporaryDirectory(prefix='theora-swe-image-') as folder:
            context = Path(folder)
            (context / 'Dockerfile').write_bytes(recipe)
            command = ['docker', 'build', '--platform', 'linux/amd64',
                       '--build-arg', 'BASE_IMAGE=' + official_digest,
                       '--label', 'org.theora.swebench.base=' + official_digest,
                       '--label', 'org.theora.swebench.git=' + GIT_VERSION,
                       '--tag', tag, str(context)]
            result = subprocess.run(command, stdout=log, stderr=subprocess.STDOUT, timeout=1800)
        if result.returncode:
            raise RuntimeError(f'Solver image build exited {result.returncode}; see {log_path}')
        image_id = _image_id(tag, official_digest)
        if image_id is None:
            raise RuntimeError(f'Solver image build produced no image; see {log_path}')
        log.write('built_solver_image=' + image_id + '\n')
        return image_id
