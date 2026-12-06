BEGIN IMMEDIATE;

CREATE TABLE IF NOT EXISTS goals (
    id TEXT PRIMARY KEY NOT NULL,
    repo TEXT NOT NULL,
    base TEXT NOT NULL,
    spec TEXT NOT NULL,
    run_dir TEXT NOT NULL,
    snapshot_ref TEXT NOT NULL,
    checkout TEXT,
    spec_notice TEXT NOT NULL DEFAULT '',
    workspace TEXT NOT NULL,
    status TEXT NOT NULL,
    end_reason TEXT
);

CREATE TABLE IF NOT EXISTS wheels (
    goal_id TEXT NOT NULL REFERENCES goals(id),
    number INTEGER NOT NULL,
    started_at TEXT NOT NULL,
    ended_at TEXT,
    candidate_snapshot TEXT,
    verdict TEXT,
    intervention_stage TEXT,
    PRIMARY KEY (goal_id, number)
);

CREATE TABLE IF NOT EXISTS pieces (
    goal_id TEXT NOT NULL,
    wheel INTEGER NOT NULL,
    id TEXT NOT NULL,
    description TEXT NOT NULL,
    acceptance INTEGER NOT NULL,
    status TEXT NOT NULL,
    start_snapshot TEXT,
    end_snapshot TEXT,
    report TEXT,
    commands TEXT,
    finished_order INTEGER,
    delivery_path TEXT,
    delivery_offset INTEGER,
    delivered INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (goal_id, id),
    FOREIGN KEY (goal_id, wheel) REFERENCES wheels(goal_id, number)
);

CREATE TABLE IF NOT EXISTS sessions (
    id INTEGER PRIMARY KEY,
    goal_id TEXT NOT NULL REFERENCES goals(id),
    wheel INTEGER,
    piece_id TEXT,
    role TEXT NOT NULL,
    started_at TEXT NOT NULL,
    ended_at TEXT,
    end_reason TEXT,
    checkpoint_path TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS handoffs (
    goal_id TEXT NOT NULL,
    wheel INTEGER NOT NULL,
    facts TEXT NOT NULL,
    interpretation TEXT NOT NULL,
    PRIMARY KEY (goal_id, wheel),
    FOREIGN KEY (goal_id, wheel) REFERENCES wheels(goal_id, number)
);

CREATE TABLE IF NOT EXISTS decisions (
    goal_id TEXT NOT NULL REFERENCES goals(id),
    wheel INTEGER,
    actor TEXT NOT NULL,
    situation TEXT NOT NULL,
    choice TEXT NOT NULL,
    reason TEXT NOT NULL,
    recorded_at TEXT NOT NULL,
    notified INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS events (
    goal_id TEXT NOT NULL REFERENCES goals(id),
    wheel INTEGER,
    piece_id TEXT,
    sequence INTEGER NOT NULL,
    recorded_at TEXT NOT NULL,
    role TEXT NOT NULL,
    kind TEXT NOT NULL,
    summary TEXT NOT NULL,
    transcript_path TEXT,
    transcript_line INTEGER,
    PRIMARY KEY (goal_id, sequence)
);

CREATE TABLE IF NOT EXISTS usage (
    goal_id TEXT NOT NULL REFERENCES goals(id),
    wheel INTEGER,
    piece_id TEXT,
    role TEXT NOT NULL,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    account TEXT NOT NULL,
    tokens INTEGER NOT NULL,
    recorded_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS acceptance (
    goal_id TEXT PRIMARY KEY NOT NULL REFERENCES goals(id),
    command TEXT NOT NULL,
    file_hashes TEXT NOT NULL,
    snapshot TEXT NOT NULL,
    pinned_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS verdicts (
    goal_id TEXT NOT NULL,
    wheel INTEGER NOT NULL,
    snapshot TEXT NOT NULL,
    verdict TEXT NOT NULL,
    recorded_at TEXT NOT NULL,
    PRIMARY KEY (goal_id, wheel),
    FOREIGN KEY (goal_id, wheel) REFERENCES wheels(goal_id, number)
);

CREATE TABLE IF NOT EXISTS landings (
    goal_id TEXT NOT NULL REFERENCES goals(id),
    base_branch TEXT NOT NULL,
    commit_hash TEXT NOT NULL,
    push_result TEXT NOT NULL,
    worktree_action TEXT NOT NULL,
    backup_snapshot TEXT,
    recorded_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS pair_metrics (
    project TEXT NOT NULL,
    goal_id TEXT NOT NULL REFERENCES goals(id),
    metrics TEXT NOT NULL,
    recorded_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS accounts (
    provider TEXT NOT NULL,
    account TEXT NOT NULL,
    quota TEXT NOT NULL,
    state TEXT NOT NULL,
    PRIMARY KEY (provider, account)
);

CREATE TABLE IF NOT EXISTS models (
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    context_window INTEGER NOT NULL,
    queried_at TEXT NOT NULL,
    PRIMARY KEY (provider, model)
);

COMMIT;
