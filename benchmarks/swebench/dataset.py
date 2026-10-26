"""Freeze a problem selection while keeping grading data outside solver input."""

import hashlib
import json
import random
import re
import shutil
import tempfile
from pathlib import Path


DEFAULT_DATASET = "SWE-bench/SWE-bench_Verified"
SOLVER_FIELDS = ("instance_id", "repo", "base_commit", "problem_statement", "image")
ID_PATTERN = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,159}")
REPO_PATTERN = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.-]*/[A-Za-z0-9][A-Za-z0-9_.-]*")
SHA_PATTERN = re.compile(r"[0-9a-f]{40}")
IMAGE_PATTERN = re.compile(
    r"(?:docker\.io/)?swebench/[a-z0-9][a-z0-9._-]*"
    r"(?::[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}|@sha256:[0-9a-f]{64})?"
)


def validate_instance(row):
    """Return only permitted solver fields; never pass through arbitrary row keys."""
    if not isinstance(row, dict):
        raise ValueError("Each dataset row must be an object")
    missing = [key for key in SOLVER_FIELDS if key not in row]
    if missing:
        raise ValueError(
            "Dataset row is missing " + ", ".join(missing)
            + "; use a current SWE-bench dataset with explicit image metadata"
        )
    instance = {key: row[key] for key in SOLVER_FIELDS}
    for key, value in instance.items():
        if not isinstance(value, str) or not value.strip() or "\x00" in value:
            raise ValueError(f"Invalid {key}: expected a nonempty string")
    for key, pattern in (
        ("instance_id", ID_PATTERN), ("repo", REPO_PATTERN),
        ("base_commit", SHA_PATTERN), ("image", IMAGE_PATTERN),
    ):
        if pattern.fullmatch(instance[key]) is None:
            raise ValueError(f"Invalid {key} in {instance['instance_id']!r}")
    if "/../" in instance["image"] or ".." in instance["repo"].split("/"):
        raise ValueError("Dataset paths must not traverse directories")
    return instance


def _load_rows(dataset, revision, rows_file):
    if rows_file is not None:
        contents = Path(rows_file).read_bytes()
        rows = []
        for number, line in enumerate(contents.splitlines(), 1):
            if not line.strip():
                continue
            try:
                rows.append(json.loads(line))
            except (ValueError, UnicodeDecodeError) as error:
                raise ValueError(f"Invalid dataset JSON at line {number}") from error
        digest = hashlib.sha256(contents).hexdigest()
        return rows, revision or f"sha256:{digest}", "local-jsonl", digest
    try:
        from datasets import load_dataset
        from huggingface_hub import HfApi
    except ImportError as error:
        raise RuntimeError("Install benchmarks/swebench/requirements.txt before downloading datasets") from error
    resolved = HfApi().dataset_info(dataset, revision=revision).sha
    if not isinstance(resolved, str) or SHA_PATTERN.fullmatch(resolved) is None:
        raise ValueError("Hugging Face did not return an exact dataset commit SHA")
    rows = list(load_dataset(dataset, revision=resolved, split="test"))
    return rows, resolved, "huggingface", None


def _select(rows, count, seed, instances):
    indexed = {}
    for row in rows:
        instance = validate_instance(row)
        identifier = instance["instance_id"]
        if identifier in indexed:
            raise ValueError(f"Duplicate dataset instance: {identifier}")
        indexed[identifier] = row
    if instances is not None:
        if not instances or len(instances) != len(set(instances)):
            raise ValueError("Explicit instance IDs must be nonempty and unique")
        for identifier in instances:
            if not isinstance(identifier, str) or ID_PATTERN.fullmatch(identifier) is None:
                raise ValueError("Invalid explicit instance ID")
            if identifier not in indexed:
                raise ValueError(f"Unknown instance: {identifier}")
        identifiers = list(instances)
    else:
        if count > len(indexed):
            raise ValueError(f"Requested {count} problems, but the dataset has {len(indexed)}")
        identifiers = sorted(random.Random(seed).sample(sorted(indexed), count))
    return [indexed[identifier] for identifier in identifiers]


def _json_bytes(value):
    return (json.dumps(value, ensure_ascii=False, sort_keys=True, allow_nan=False) + "\n").encode("utf-8")


def _publish(output, manifest, evaluation):
    output.parent.mkdir(parents=True, exist_ok=True)
    staging = Path(tempfile.mkdtemp(prefix=f".{output.name}-", dir=output.parent))
    try:
        (staging / "eval-dataset.jsonl").write_bytes(evaluation)
        (staging / "manifest.json").write_bytes(_json_bytes(manifest))
        if output.exists() or output.is_symlink():
            raise FileExistsError(f"Output already exists: {output}")
        staging.rename(output)
    finally:
        if staging.exists():
            shutil.rmtree(staging)


def prepare(output, *, dataset=DEFAULT_DATASET, revision=None, count=1, seed=17,
            instances=None, rows_file=None):
    """Create a new prepared set and return its manifest (no model/Docker calls)."""
    output = Path(output)
    if output.exists() or output.is_symlink():
        raise FileExistsError(f"Output already exists: {output}")
    if not isinstance(dataset, str) or REPO_PATTERN.fullmatch(dataset) is None:
        raise ValueError("Dataset must be a Hugging Face owner/name identifier")
    if type(count) is not int or count < 1:
        raise ValueError("count must be a positive integer")
    if type(seed) is not int:
        raise ValueError("seed must be an integer")
    if revision is not None and (not isinstance(revision, str) or not revision.strip()):
        raise ValueError("revision must be a nonempty string")
    rows, resolved, source, digest = _load_rows(dataset, revision, rows_file)
    selected = _select(rows, count, seed, instances)
    evaluation = b"".join(_json_bytes(row) for row in selected)
    manifest = {
        "dataset": dataset,
        "revision": resolved,
        "source": source,
        "split": "test",
        "seed": seed,
        "instance_ids": [row["instance_id"] for row in selected],
        "instances": [validate_instance(row) for row in selected],
        "eval_dataset_sha256": hashlib.sha256(evaluation).hexdigest(),
    }
    if digest is not None:
        manifest["source_sha256"] = digest
    _publish(output, manifest, evaluation)
    return manifest
