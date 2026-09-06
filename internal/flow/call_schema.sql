CREATE TABLE IF NOT EXISTS flow_call_resources (
 kind TEXT NOT NULL, resource_key TEXT NOT NULL, capacity INTEGER NOT NULL CHECK(capacity>0),
 PRIMARY KEY(kind,resource_key)
);
CREATE TABLE IF NOT EXISTS flow_call_routes (
 route BLOB PRIMARY KEY
);
CREATE TABLE IF NOT EXISTS flow_call_reservations (
 id TEXT PRIMARY KEY, project TEXT NOT NULL, run_id TEXT NOT NULL,
 agent_run TEXT NOT NULL, invocation TEXT NOT NULL UNIQUE, dispatch TEXT NOT NULL UNIQUE,
 binding BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS flow_call_states (
 reservation_id TEXT PRIMARY KEY REFERENCES flow_call_reservations(id),
 state TEXT NOT NULL CHECK(state IN ('quarantined','released'))
);
CREATE TABLE IF NOT EXISTS flow_call_holds (
 reservation_id TEXT NOT NULL REFERENCES flow_call_reservations(id),
 kind TEXT NOT NULL, resource_key TEXT NOT NULL,
 PRIMARY KEY(reservation_id,kind),
 FOREIGN KEY(kind,resource_key) REFERENCES flow_call_resources(kind,resource_key)
);
