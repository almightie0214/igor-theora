CREATE TABLE crew_revisions (
 project TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0),
 digest BLOB NOT NULL CHECK(length(digest)=32),
 content BLOB NOT NULL,
 PRIMARY KEY(project,revision)
);
CREATE TABLE crew_receipts (
 project TEXT NOT NULL,
 command TEXT NOT NULL,
 payload_digest BLOB NOT NULL CHECK(length(payload_digest)=32),
 revision INTEGER NOT NULL,
 PRIMARY KEY(project,command),
 FOREIGN KEY(project,revision) REFERENCES crew_revisions(project,revision)
);
CREATE VIEW crew_current_work_agents AS
WITH current AS (
 SELECT revisions.project,revisions.revision,revisions.digest,revisions.content
 FROM crew_revisions AS revisions
 WHERE revisions.revision=(SELECT max(latest.revision) FROM crew_revisions AS latest WHERE latest.project=revisions.project)
)
SELECT current.project,current.revision,current.digest,
 json_extract(agent.value,'$.ID') AS agent,
 json_extract(agent.value,'$.Role') AS role,
 json_extract(role.value,'$.Output') AS output,
 json_extract(role.value,'$.Skills') AS skills,
 json_extract(agent.value,'$.Tools') AS tools
FROM current
JOIN json_each(current.content,'$.Registry.Agents') AS agent
JOIN json_each(current.content,'$.Registry.Roles') AS role
 ON json_extract(role.value,'$.ID')=json_extract(agent.value,'$.Role')
WHERE EXISTS (
 SELECT 1 FROM json_each(current.content,'$.Contracts') AS contract
 WHERE json_extract(contract.value,'$.Role')=json_extract(agent.value,'$.Role')
)
AND EXISTS (
 SELECT 1 FROM json_each(current.content,'$.Routes') AS route
 WHERE json_extract(route.value,'$.Role')=json_extract(agent.value,'$.Role')
);
