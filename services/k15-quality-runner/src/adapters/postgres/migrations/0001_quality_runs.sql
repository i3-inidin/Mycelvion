-- Quality runs, and what came of every question (K15 LLD 4.2 and 4.4). There is no text of a question or
-- an answer. Identifiers sort by time, byte by byte.
CREATE TABLE quality_run (
  id text COLLATE "C" PRIMARY KEY,
  test_set text NOT NULL,
  test_set_version text NOT NULL,
  area text NOT NULL,
  platform_version text NOT NULL,
  reason text NOT NULL CHECK (reason IN ('nightly', 'update', 'manual')),
  state text NOT NULL CHECK (state IN ('running', 'completed', 'failed')),
  questions integer NOT NULL,
  started timestamptz NOT NULL,
  ended timestamptz,
  -- The code of the error with which the run has failed, otherwise empty.
  error text NOT NULL DEFAULT '',
  -- The results of a completed run in the form of contract k15.quality.v1.
  results jsonb NOT NULL DEFAULT '[]',
  -- The process that carries out the run, and its last sign of life.
  instance text NOT NULL,
  seen timestamptz NOT NULL DEFAULT now(),
  CHECK ((state = 'running') = (ended IS NULL))
);
-- Only one run takes place at a time, whatever test set it is about.
CREATE UNIQUE INDEX quality_run_running ON quality_run (state) WHERE state = 'running';
CREATE INDEX quality_run_of_test_set ON quality_run (test_set, id DESC);
CREATE INDEX quality_run_of_area ON quality_run (area, id DESC);

-- The verdicts of completed runs, in the order of the questions.
CREATE TABLE verdict (
  quality_run text COLLATE "C" NOT NULL REFERENCES quality_run ON DELETE CASCADE,
  position integer NOT NULL,
  test_case text NOT NULL,
  -- The name of the test person in the test set.
  person text NOT NULL,
  -- The hash of the case: two runs are compared only over cases that are the same in both.
  content text NOT NULL,
  question_class text NOT NULL,
  kind text NOT NULL,
  outcome text NOT NULL,
  reasons text[] NOT NULL,
  -- Milliseconds until the first claim, 0 without one, and until the whole answer.
  first_claim bigint NOT NULL,
  complete bigint NOT NULL,
  -- The run (I-01) in which the question was asked.
  run text NOT NULL,
  PRIMARY KEY (quality_run, position)
);
