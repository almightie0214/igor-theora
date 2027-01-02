BEGIN IMMEDIATE;

CREATE TABLE IF NOT EXISTS item_lifetimes (
    id TEXT PRIMARY KEY NOT NULL,
    created_at TEXT NOT NULL,
    opened_at TEXT NOT NULL,
    archived_at TEXT,
    pack_hash TEXT,
    repo TEXT,
    title TEXT,
    status TEXT,
    landing_pending INTEGER NOT NULL DEFAULT 0,
    linked_item TEXT REFERENCES item_lifetimes(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS item_sequences (
    prefix TEXT PRIMARY KEY,
    last_number INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS tasks (
    id TEXT PRIMARY KEY NOT NULL,
    repo TEXT NOT NULL,
    base TEXT NOT NULL,
    spec TEXT NOT NULL,
    origin_conversation TEXT REFERENCES item_lifetimes(id) ON DELETE SET NULL,
    origin_words TEXT,
    run_dir TEXT,
    snapshot_ref TEXT,
    checkout TEXT,
    review TEXT NOT NULL DEFAULT '{}',
    meter TEXT NOT NULL DEFAULT '{}',
    spec_notice TEXT NOT NULL DEFAULT '',
    workspace TEXT,
    stage_name TEXT,
    stage_started_at TEXT,
    stage_session_id INTEGER,
    stage_check TEXT,
    status TEXT NOT NULL,
    end_reason TEXT
);
CREATE INDEX IF NOT EXISTS active_task_stages ON tasks(id,stage_started_at) WHERE stage_started_at IS NOT NULL;

CREATE TABLE IF NOT EXISTS conversations (
    id TEXT PRIMARY KEY NOT NULL,
    repo TEXT NOT NULL,
    task_id TEXT REFERENCES item_lifetimes(id) ON DELETE SET NULL,
    title TEXT NOT NULL,
    created_at TEXT NOT NULL,
    active_at TEXT NOT NULL,
    seen_at TEXT NOT NULL,
    mode TEXT NOT NULL CHECK(mode IN ('default','auto','full')),
    model TEXT NOT NULL CHECK(json_valid(model)),
    dir TEXT NOT NULL,
    registered_through INTEGER NOT NULL DEFAULT 0,
    todos_changed INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS project_conversations ON conversations(repo,active_at DESC);
CREATE INDEX IF NOT EXISTS linked_conversations ON conversations(task_id) WHERE task_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS origin_tasks ON tasks(origin_conversation);

CREATE TABLE IF NOT EXISTS human_words (
    conversation_id TEXT NOT NULL REFERENCES conversations(id),
    seq INTEGER NOT NULL,
    body TEXT NOT NULL,
    images TEXT NOT NULL,
    files TEXT NOT NULL,
    delivery TEXT NOT NULL CHECK(delivery IN ('now','later','delivered','withdrawn')),
    recorded_at TEXT NOT NULL,
    PRIMARY KEY(conversation_id,seq)
);
-- What was in front of the person as they sent a word.
CREATE TABLE IF NOT EXISTS looking (
    conversation_id TEXT NOT NULL REFERENCES conversations(id),
    seq INTEGER NOT NULL,
    body TEXT NOT NULL,
    PRIMARY KEY(conversation_id,seq)
);
-- The comments that a word begins with, as they were made. The word holds them in the form that the assistant reads.
CREATE TABLE IF NOT EXISTS word_comments (
    conversation_id TEXT NOT NULL REFERENCES conversations(id),
    seq INTEGER NOT NULL,
    body TEXT NOT NULL,
    PRIMARY KEY(conversation_id,seq)
);
CREATE TABLE IF NOT EXISTS pins (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES conversations(id),
    pinned_at TEXT NOT NULL
);
-- Put off until a time, or with answer until the next answer. last_event is the conversation's newest event then: what came
-- later is new.
CREATE TABLE IF NOT EXISTS snoozes (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES conversations(id),
    until TEXT NOT NULL,
    last_event INTEGER NOT NULL
);
-- When a waiting word goes. missed: the time passed while the console could not send it, so it waits for the person.
CREATE TABLE IF NOT EXISTS timed (
    conversation_id TEXT NOT NULL REFERENCES conversations(id),
    seq INTEGER NOT NULL,
    at TEXT NOT NULL,
    missed INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(conversation_id,seq)
);
CREATE TABLE IF NOT EXISTS labels (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS labeled (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES conversations(id),
    label_id INTEGER NOT NULL REFERENCES labels(id)
);
-- Where the person put a conversation among the pinned, or among those with its label.
CREATE TABLE IF NOT EXISTS orders (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES conversations(id),
    place INTEGER NOT NULL
);
-- Words not sent yet: left in the message box (input), put aside (stash), or cleared from the box in one go (erased).
-- Those for new conversations have no conversation_id: an input for each one not sent, and the others for all of them.
CREATE TABLE IF NOT EXISTS drafts (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    conversation_id TEXT REFERENCES conversations(id),
    place TEXT NOT NULL CHECK(place IN ('input','stash','erased')),
    body TEXT NOT NULL,
    files TEXT NOT NULL,
    comments TEXT NOT NULL,
    saved_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS conversation_drafts ON drafts(conversation_id,place);
-- Where a new conversation begins once its words are sent.
CREATE TABLE IF NOT EXISTS starts (
    draft_id INTEGER PRIMARY KEY REFERENCES drafts(id) ON DELETE CASCADE,
    repo TEXT NOT NULL,
    task_id TEXT REFERENCES item_lifetimes(id) ON DELETE SET NULL,
    mode TEXT NOT NULL,
    planning INTEGER NOT NULL CHECK(planning IN (0,1)),
    model TEXT NOT NULL CHECK(json_valid(model)),
    left_out TEXT NOT NULL CHECK(json_valid(left_out))
);
-- Those of them that begin in a new worktree, with the branch it starts from and whether it takes over what is not committed.
CREATE TABLE IF NOT EXISTS start_places (
    draft_id INTEGER PRIMARY KEY REFERENCES drafts(id) ON DELETE CASCADE,
    branch TEXT NOT NULL,
    changes INTEGER NOT NULL CHECK(changes IN (0,1)),
    models TEXT NOT NULL CHECK(json_valid(models)) -- to compare, null for one conversation
);
-- The tabs a window of this kind was last left with, for the next one that opens without an address.
CREATE TABLE IF NOT EXISTS layouts (
    screen TEXT PRIMARY KEY NOT NULL CHECK(screen IN ('wide','phone')),
    body TEXT NOT NULL CHECK(json_valid(body))
);
CREATE TABLE IF NOT EXISTS todos (
    conversation_id TEXT NOT NULL REFERENCES conversations(id),
    position INTEGER NOT NULL,
    body TEXT NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('todo','doing','done')),
    source_seq INTEGER,
    PRIMARY KEY(conversation_id,position),
    FOREIGN KEY(conversation_id,source_seq) REFERENCES human_words(conversation_id,seq)
);

CREATE TABLE IF NOT EXISTS rounds (
    task_id TEXT NOT NULL REFERENCES tasks(id),
    number INTEGER NOT NULL,
    started_at TEXT NOT NULL,
    ended_at TEXT,
    candidate_snapshot TEXT,
    verdict TEXT,
    intervention_stage TEXT,
    PRIMARY KEY (task_id, number)
);

CREATE TABLE IF NOT EXISTS pieces (
    task_id TEXT NOT NULL REFERENCES tasks(id),
    id TEXT NOT NULL,
    description TEXT NOT NULL,
    status TEXT NOT NULL,
    start_snapshot TEXT,
    end_snapshot TEXT,
    report TEXT,
    commands TEXT,
    PRIMARY KEY (task_id, id)
);

CREATE TABLE IF NOT EXISTS piece_rounds (
    task_id TEXT NOT NULL,
    round INTEGER NOT NULL,
    piece_id TEXT NOT NULL,
    PRIMARY KEY (task_id, round, piece_id),
    FOREIGN KEY (task_id, piece_id) REFERENCES pieces(task_id, id),
    FOREIGN KEY (task_id, round) REFERENCES rounds(task_id, number)
);

CREATE TABLE IF NOT EXISTS sessions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id TEXT NOT NULL REFERENCES tasks(id),
    round INTEGER,
    piece_id TEXT,
    role TEXT NOT NULL,
    started_at TEXT NOT NULL,
    ended_at TEXT,
    end_reason TEXT,
    checkpoint_path TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS task_sessions ON sessions(task_id);

CREATE TABLE IF NOT EXISTS handoffs (
    task_id TEXT NOT NULL,
    round INTEGER NOT NULL,
    facts TEXT NOT NULL,
    interpretation TEXT NOT NULL,
    PRIMARY KEY (task_id),
    FOREIGN KEY (task_id, round) REFERENCES rounds(task_id, number)
);

CREATE TABLE IF NOT EXISTS decisions (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT NOT NULL CHECK (kind IN ('decision','intervention','landing','stop')),
    task_id TEXT NOT NULL REFERENCES tasks(id),
    round INTEGER,
    actor TEXT NOT NULL,
    situation TEXT NOT NULL,
    choice TEXT NOT NULL,
    reason TEXT NOT NULL,
    recorded_at TEXT NOT NULL,
    notified INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id TEXT REFERENCES tasks(id),
    conversation_id TEXT REFERENCES conversations(id),
    data TEXT,
    round INTEGER,
    piece_id TEXT,
    sequence INTEGER NOT NULL,
    recorded_at TEXT NOT NULL,
    role TEXT NOT NULL,
    kind TEXT NOT NULL,
    summary TEXT NOT NULL,
    transcript_path TEXT,
    transcript_line INTEGER,
    CHECK ((task_id IS NULL) != (conversation_id IS NULL)),
    UNIQUE (task_id, sequence),
    UNIQUE (conversation_id, sequence)
);

CREATE TABLE IF NOT EXISTS stars (
    event_id INTEGER PRIMARY KEY NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    conversation_id TEXT NOT NULL REFERENCES conversations(id)
);
CREATE INDEX IF NOT EXISTS conversation_stars ON stars(conversation_id);
-- What a person went back over, row by row as it was in events, under the event of their going back. It returns there when
-- they take that back.
CREATE TABLE IF NOT EXISTS rewound (
    id INTEGER PRIMARY KEY NOT NULL,
    rewind INTEGER NOT NULL,
    conversation_id TEXT NOT NULL REFERENCES conversations(id),
    data TEXT,
    sequence INTEGER NOT NULL,
    recorded_at TEXT NOT NULL,
    role TEXT NOT NULL,
    kind TEXT NOT NULL,
    summary TEXT NOT NULL,
    starred INTEGER NOT NULL,
    UNIQUE (conversation_id, sequence)
);
-- A conversation that began with the first part of another, up to an answer there. What the lists tell of the other is not in it.
CREATE TABLE IF NOT EXISTS forks (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES conversations(id),
    origin_conversation TEXT REFERENCES item_lifetimes(id) ON DELETE SET NULL,
    answer INTEGER NOT NULL,
    carried INTEGER NOT NULL CHECK(carried IN (0,1)), -- it goes on from all of the other, compacted before the first request
    unsaved TEXT NOT NULL -- the turns before it that changed files, for it has no backups of them
);
CREATE INDEX IF NOT EXISTS forked_off ON forks(origin_conversation);
-- The conversations that only read until the person lets a plan begin, or picks another mode.
CREATE TABLE IF NOT EXISTS planning (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES conversations(id)
);
-- What the person kept out of a conversation when they began it. One without a row has everything.
CREATE TABLE IF NOT EXISTS left_out (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES conversations(id),
    names TEXT NOT NULL CHECK(json_valid(names))
);
-- The conversations that work in a folder checked out of their project for them alone. The others work in the project's.
CREATE TABLE IF NOT EXISTS worktrees (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES conversations(id),
    folder TEXT NOT NULL,
    branch TEXT NOT NULL,
    base TEXT NOT NULL, -- the commit it began at
    origin TEXT NOT NULL, -- the branch that led there then
    compared TEXT NOT NULL DEFAULT '', -- the first of the conversations that got the same words, to compare what their models do
    state TEXT NOT NULL CHECK(state IN ('new','made','cleared')), -- new: nobody has written in the folder yet; cleared: it was removed, and turns.git keeps what was in there
    line TEXT NOT NULL CHECK(json_valid(line)), -- the times that the folder was made, each from what was left of the one before; those with the same last one work in the same folder
    behind INTEGER NOT NULL DEFAULT 0 CHECK(behind IN (0,1)) -- cleared, but others went on in the folder and know better what was in there
);
-- The folders of cleared worktrees that are still to be removed, under the names they got then.
CREATE TABLE IF NOT EXISTS cleared_worktrees (
    trash TEXT PRIMARY KEY NOT NULL,
    folder TEXT NOT NULL,
    project TEXT NOT NULL,
    branch TEXT NOT NULL,
    kept INTEGER NOT NULL DEFAULT 0 CHECK(kept IN (0,1)) -- 0: no conversation has yet what is in there, so it gets its name back
);
-- The conversations in which the person asks something on the side of the one that they forked off. They only read, and no
-- list of conversations has them. One that was closed goes after a while.
CREATE TABLE IF NOT EXISTS side_questions (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES conversations(id),
    closed_at TEXT
);
-- What runs by itself at set times. body is what to say, every when, and since the time from which its turns count. One that
-- was deleted can come back until the next cleanup.
CREATE TABLE IF NOT EXISTS schedules (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    kind TEXT NOT NULL CHECK(kind IN ('ask','task')),
    name TEXT NOT NULL,
    repo TEXT NOT NULL,
    body TEXT NOT NULL,
    model TEXT NOT NULL CHECK(json_valid(model)),
    every TEXT NOT NULL CHECK(json_valid(every)),
    paused INTEGER NOT NULL DEFAULT 0,
    since TEXT NOT NULL,
    deleted_at TEXT
);
-- The turns of a schedule. item is the conversation or Task that a turn began, answer what the next turn hears of it, and
-- archived_at when it was put away because there was nothing to tell.
CREATE TABLE IF NOT EXISTS schedule_runs (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    schedule INTEGER NOT NULL REFERENCES schedules(id) ON DELETE CASCADE,
    at TEXT NOT NULL,
    result TEXT NOT NULL CHECK(result IN ('running','answered','nothing','landed','unchanged','stopped','skipped','missed','failed')),
    reason TEXT NOT NULL,
    count INTEGER NOT NULL DEFAULT 1,
    item TEXT REFERENCES item_lifetimes(id) ON DELETE SET NULL,
    blocked INTEGER NOT NULL DEFAULT 0,
    answer TEXT NOT NULL DEFAULT '',
    started_at TEXT NOT NULL,
    ended_at TEXT,
    archived_at TEXT
);
CREATE INDEX IF NOT EXISTS runs_of_schedule ON schedule_runs(schedule);
CREATE INDEX IF NOT EXISTS run_of_item ON schedule_runs(item);
-- The conversations that a schedule began. held: the turn that it began, in which nobody is there to ask, is not over.
CREATE TABLE IF NOT EXISTS scheduled (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES conversations(id),
    name TEXT NOT NULL,
    held INTEGER NOT NULL
);
-- What was said in archived conversations, so that it is found without opening the archives.
CREATE TABLE IF NOT EXISTS archived_texts (
    event_id INTEGER PRIMARY KEY NOT NULL,
    conversation_id TEXT NOT NULL REFERENCES item_lifetimes(id) ON DELETE CASCADE,
    role TEXT NOT NULL,
    body TEXT NOT NULL,
    recorded_at TEXT NOT NULL,
    starred INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS archived_conversation_texts ON archived_texts(conversation_id);
CREATE TABLE IF NOT EXISTS archived_comments (
    event_id INTEGER PRIMARY KEY NOT NULL REFERENCES archived_texts(event_id) ON DELETE CASCADE,
    body TEXT NOT NULL
);
-- How many files the worktree of an archived conversation held that were not committed. Only its archive has them.
CREATE TABLE IF NOT EXISTS archived_changes (
    conversation_id TEXT PRIMARY KEY NOT NULL REFERENCES item_lifetimes(id) ON DELETE CASCADE,
    files INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS conversation_events ON events(conversation_id,kind,id);
CREATE INDEX IF NOT EXISTS conversation_role_events ON events(conversation_id,role,id) WHERE conversation_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS session_events ON events(task_id, transcript_path, kind, id);
CREATE INDEX IF NOT EXISTS task_decisions ON decisions(task_id, notified);

-- The original calls travel with the item and its sessions.
CREATE TABLE IF NOT EXISTS usage (
    task_id TEXT REFERENCES tasks(id),
    conversation_id TEXT REFERENCES conversations(id),
    round INTEGER,
    piece_id TEXT,
    role TEXT NOT NULL,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    account TEXT NOT NULL,
    session_id INTEGER REFERENCES sessions(id),
    input INTEGER,
    cached_input INTEGER,
    output INTEGER,
    recorded_at TEXT NOT NULL,
    cache_write INTEGER, host_cli INTEGER,
    CHECK ((task_id IS NULL) != (conversation_id IS NULL))
);

CREATE INDEX IF NOT EXISTS conversation_usage ON usage(conversation_id);
CREATE INDEX IF NOT EXISTS session_usage ON usage(session_id);
CREATE INDEX IF NOT EXISTS task_usage ON usage(task_id);

-- Reporting fields of the calls in the pack. An empty array is a known zero, not a missing projection.
CREATE TABLE IF NOT EXISTS archived_usage (
    item TEXT PRIMARY KEY NOT NULL REFERENCES item_lifetimes(id) ON DELETE CASCADE,
    calls TEXT NOT NULL CHECK(json_type(calls)='array')
);

CREATE TABLE IF NOT EXISTS messages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id TEXT NOT NULL REFERENCES tasks(id),
    conversation_id TEXT REFERENCES item_lifetimes(id) ON DELETE SET NULL,
    body TEXT NOT NULL,
    recorded_at TEXT NOT NULL,
    delivered_at TEXT
);

CREATE INDEX IF NOT EXISTS pending_messages ON messages(task_id) WHERE delivered_at IS NULL;

CREATE TABLE IF NOT EXISTS landings (
    task_id TEXT PRIMARY KEY NOT NULL REFERENCES tasks(id),
    round INTEGER NOT NULL,
    repository TEXT NOT NULL,
    complete INTEGER NOT NULL,
    base_branch TEXT NOT NULL,
    targets TEXT NOT NULL,
    commit_hash TEXT NOT NULL,
    push_result TEXT NOT NULL,
    worktree_action TEXT NOT NULL,
    backup_snapshot TEXT,
    recorded_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS last_pass_check_times (
    project TEXT PRIMARY KEY,
    times TEXT NOT NULL,
    recorded_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS accounts (
    provider TEXT NOT NULL,
    account TEXT NOT NULL,
    quota TEXT NOT NULL,
    state TEXT NOT NULL,
    PRIMARY KEY (provider, account)
);

-- Both model tables use the catalog key (ID@digest for custom endpoints) as provider.
CREATE TABLE IF NOT EXISTS provider_models (
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    listed INTEGER NOT NULL,
    provider_window INTEGER CHECK (provider_window > 0),
    configured_window INTEGER CHECK (configured_window > 0),
    context_window INTEGER GENERATED ALWAYS AS (coalesce(configured_window,provider_window)) STORED,
    efforts TEXT,
    service_tiers TEXT,
    PRIMARY KEY (provider, model)
);

-- Measured effort levels survive logout.
CREATE TABLE IF NOT EXISTS measured_efforts (
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    results TEXT NOT NULL,
    PRIMARY KEY (provider, model)
);

-- What a list tells of a model that says which ones are the latest. Empty and 0 are what it does not tell.
CREATE TABLE IF NOT EXISTS model_lines (
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    line TEXT NOT NULL,
    released INTEGER NOT NULL,
    rank INTEGER NOT NULL,
    hidden INTEGER NOT NULL,
    PRIMARY KEY (provider, model)
);

CREATE TABLE IF NOT EXISTS push_subscriptions (
    endpoint TEXT PRIMARY KEY,
    origin TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TRIGGER IF NOT EXISTS task_progress AFTER INSERT ON events WHEN new.task_id IS NOT NULL
BEGIN
    UPDATE item_lifetimes SET opened_at=max(opened_at,new.recorded_at) WHERE id=new.task_id;
END;

-- The turn of a schedule goes as the Task goes that it began.
CREATE TRIGGER IF NOT EXISTS scheduled_task AFTER UPDATE OF status,end_reason ON tasks
BEGIN
    UPDATE schedule_runs SET
        result=CASE WHEN new.status<>'stopped' THEN 'running'
            ELSE coalesce((SELECT iif(push_result='unchanged','unchanged','landed') FROM landings WHERE task_id=new.id AND complete=1),'stopped') END,
        reason=iif(new.status='stopped' AND NOT EXISTS(SELECT 1 FROM landings WHERE task_id=new.id AND complete=1),coalesce(new.end_reason,''),''),
        ended_at=iif(new.status='stopped',strftime('%Y-%m-%dT%H:%M:%f000000Z','now'),NULL)
    WHERE item=new.id;
END;

CREATE TRIGGER IF NOT EXISTS word_sent AFTER INSERT ON human_words
BEGIN
    UPDATE item_lifetimes SET opened_at=max(opened_at,new.recorded_at) WHERE id=new.conversation_id;
END;

CREATE VIEW IF NOT EXISTS task_list AS
SELECT t.id,t.origin_conversation,t.status,t.end_reason,t.repo,t.base,t.run_dir,t.spec->>'title' AS title,
       i.created_at,i.opened_at,0 AS archived
FROM tasks t JOIN item_lifetimes i USING(id)
UNION ALL
SELECT id,linked_item,status,NULL,repo,'',NULL,title,created_at,opened_at,1
FROM item_lifetimes WHERE archived_at IS NOT NULL AND id LIKE 'T-%';

CREATE VIEW IF NOT EXISTS conversation_list AS
SELECT c.id,c.repo,c.task_id,c.title,c.created_at,c.active_at,c.seen_at,c.mode,c.model,c.dir,
       i.opened_at,NULL AS archived_status,0 AS archived
FROM conversations c JOIN item_lifetimes i USING(id)
UNION ALL
SELECT id,repo,linked_item,title,created_at,opened_at,'','','{}','',opened_at,status,1
FROM item_lifetimes WHERE archived_at IS NOT NULL AND id LIKE 'C-%';

COMMIT;
