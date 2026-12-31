-- Test runs with their tests and the calls of tools in them (K08 LLD 4 and 7). The identifiers sort by the time
-- at which something was begun, byte by byte.
CREATE TABLE test_run (
  id text COLLATE "C" PRIMARY KEY,
  entry text NOT NULL,
  draft text COLLATE "C" REFERENCES draft ON DELETE CASCADE,
  subject text NOT NULL,
  reason text NOT NULL,
  state text NOT NULL,
  manifest_hash text NOT NULL,
  suite_hash text NOT NULL,
  -- What is tested, as JSON. It stays as it is when the draft changes.
  plan text NOT NULL,
  started timestamptz NOT NULL,
  started_by text NOT NULL,
  ended timestamptz,
  -- The code of the error that has ended the run, empty without one.
  problem text NOT NULL DEFAULT '',
  -- The report as JSON, as soon as every test has ended.
  report text,
  report_hash text NOT NULL DEFAULT '',
  -- The entry of the verdict in the evidence chain, as JSON.
  evidence text,
  CONSTRAINT verdict_has_proof CHECK (state NOT IN ('passed', 'failed') OR evidence IS NOT NULL)
);

-- At most one run of the same state of an agent has not ended.
CREATE UNIQUE INDEX test_run_active ON test_run (entry, subject) WHERE state IN ('running', 'review');
CREATE INDEX test_run_draft ON test_run (draft, id);

CREATE TABLE test (
  id text COLLATE "C" PRIMARY KEY,
  run text COLLATE "C" NOT NULL REFERENCES test_run ON DELETE CASCADE,
  case_id text NOT NULL,
  number integer NOT NULL CHECK (number > 0),
  state text NOT NULL,
  -- The number of the test at K06, empty as long as K08 does not know it.
  session text NOT NULL DEFAULT '',
  -- When somebody has to look after the test again. Whoever takes a step moves it, so that nobody else does.
  due timestamptz NOT NULL,
  -- What the test has shown, as JSON, and what the agent did, as K06 has said it.
  finding text,
  transcript text,
  UNIQUE (run, case_id, number),
  CONSTRAINT end_has_finding CHECK (state <> 'ended' OR finding IS NOT NULL)
);

CREATE INDEX test_due ON test (due) WHERE state <> 'ended';
CREATE INDEX test_running ON test (run) WHERE state = 'running';
CREATE UNIQUE INDEX test_session ON test (session) WHERE session <> '';

-- The calls that agents have made in tests. Those with an answer have to be in the transcript.
CREATE TABLE call (
  id text COLLATE "C" PRIMARY KEY,
  test text COLLATE "C" NOT NULL REFERENCES test ON DELETE CASCADE,
  tool text NOT NULL,
  arguments text NOT NULL,
  answered boolean NOT NULL
);

CREATE INDEX call_test ON call (test);
