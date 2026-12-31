-- Sessions of agents (K06 LLD 7). What is looked for has a column; content has the whole session as the
-- domain writes it. Texts are empty, not null, when there is nothing to say.

-- What the brief of a session says about the agent, by its hash. Sessions of the same version share it.
CREATE TABLE definition (
  hash text PRIMARY KEY,
  content jsonb NOT NULL
);

CREATE TABLE session (
  id uuid PRIMARY KEY,
  -- Who has started it with which key and which request, so that the same request starts it once.
  starter text NOT NULL,
  request text NOT NULL,
  request_hash text NOT NULL,
  definition text NOT NULL REFERENCES definition,
  state text NOT NULL CHECK (state IN ('starting', 'running', 'waiting', 'blocked', 'ended')),
  mode text NOT NULL CHECK (mode IN ('interactive', 'trigger', 'workflow', 'test')),
  area text NOT NULL,
  agent text NOT NULL,
  deployment uuid,
  person text NOT NULL,
  delegation uuid,
  -- The run in which its steps are, and what K02 has granted for them.
  run uuid NOT NULL,
  runtime uuid,
  task_grant uuid,
  -- Key of the agent program, by which the session proxy finds the session.
  thumbprint text NOT NULL DEFAULT '',
  -- Declarations at K11 about which somebody has to decide.
  pending uuid[] NOT NULL DEFAULT '{}',
  started timestamptz NOT NULL,
  -- When it ends by itself if nothing happens before.
  due timestamptz NOT NULL,
  ended timestamptz,
  -- Every change has the next number, so that whoever waits for one sees it.
  revision bigint NOT NULL,
  content jsonb NOT NULL,
  CONSTRAINT session_request UNIQUE (starter, request)
);
CREATE UNIQUE INDEX session_thumbprint ON session (thumbprint) WHERE thumbprint <> '';
CREATE INDEX session_due ON session (due) WHERE state <> 'ended';
CREATE INDEX session_pending ON session USING gin (pending) WHERE state <> 'ended';
CREATE INDEX session_ended ON session (ended) WHERE state = 'ended';
CREATE INDEX session_run ON session (run);
CREATE INDEX session_agent ON session (agent, id);
CREATE INDEX session_person ON session (person, id);
CREATE INDEX session_definition ON session (definition);

-- Steps as those see them who may see the session, each with the revision that has changed it last.
CREATE TABLE step (
  session uuid NOT NULL REFERENCES session ON DELETE CASCADE,
  number integer NOT NULL,
  revision bigint NOT NULL,
  content jsonb NOT NULL,
  PRIMARY KEY (session, number)
);

-- What the agent program is told.
CREATE TABLE news (
  session uuid NOT NULL REFERENCES session ON DELETE CASCADE,
  number integer NOT NULL,
  content jsonb NOT NULL,
  PRIMARY KEY (session, number)
);

-- What was said in a session, sealed with a data key of the purpose k06.data (K18).
CREATE TABLE said (
  id uuid PRIMARY KEY,
  session uuid NOT NULL REFERENCES session ON DELETE CASCADE,
  sealed jsonb NOT NULL
);
CREATE INDEX said_session ON said (session);

-- What is still open elsewhere when a session needs it no more, until it is closed there.
CREATE TABLE closing (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  session uuid NOT NULL REFERENCES session ON DELETE CASCADE,
  kind text NOT NULL,
  name text NOT NULL,
  outcome text NOT NULL,
  tries integer NOT NULL DEFAULT 0,
  next_try timestamptz NOT NULL
);
CREATE INDEX closing_next ON closing (next_try);
CREATE INDEX closing_session ON closing (session);
