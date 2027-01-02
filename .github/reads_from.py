"""Fail when a home of the oldest release that the app updates from would lack a table or column of this one."""

import sqlite3
import subprocess
from pathlib import Path

SCHEMA = "core/store/schema.sql"


def git(*args):
    return subprocess.check_output(["git", *args], text=True, encoding="utf-8")


def opened(*schemas):
    # Run the same schema and additive upgrade as store.Open before comparing both databases.
    db = sqlite3.connect(":memory:")
    for schema in schemas:
        db.executescript(schema)
    if not db.execute("SELECT 1 FROM pragma_table_info('usage') WHERE name='host_cli'").fetchone():
        db.executescript(Path('core/store/usage_source.sql').read_text(encoding='utf-8'))
    return set(db.execute("SELECT type, name, sql FROM sqlite_master"))


def main():
    oldest = "v" + Path("installer/windows/reads-from.txt").read_text().strip()
    if not git("ls-remote", "--tags", "origin", "refs/tags/" + oldest):
        print(f"{oldest} is the release to come; no older home is updated to it")
        return
    # A checkout that has only the last commit fetches one more. A depth would cut the history of a whole repository.
    depth = ["--depth=1"] if git("rev-parse", "--is-shallow-repository").strip() == "true" else []
    git("fetch", "--quiet", *depth, "origin", "refs/tags/" + oldest)
    old = git("show", "FETCH_HEAD:" + SCHEMA)
    new = Path(SCHEMA).read_text(encoding="utf-8")
    lacking = sorted(name for _, name, _ in opened(new) - opened(old, new))
    if lacking:
        raise SystemExit(f"A home of {oldest} does not get the new form of {', '.join(lacking)}. "
                         "Raise installer/windows/reads-from.txt to the release to come.")
    print(f"A home of {oldest} opens with this schema")


if __name__ == "__main__":
    main()
