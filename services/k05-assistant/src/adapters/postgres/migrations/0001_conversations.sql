-- Conversations of people with the assistant (K05 LLD 3.1). What was asked and answered is sealed with
-- a data key for each conversation, which K18 has wrapped; without its row nobody can open it.
-- Texts are empty, not null, when there is nothing to say.
CREATE TABLE conversation (
  id uuid PRIMARY KEY,
  person text NOT NULL,
  area text NOT NULL,
  channel text NOT NULL,
  language text NOT NULL,
  data_classes text[] NOT NULL,
  key text NOT NULL,
  wrapped bytea NOT NULL,
  title bytea NOT NULL,
  -- Those that were asked, answered or not.
  questions integer NOT NULL,
  created timestamptz NOT NULL,
  active timestamptz NOT NULL,
  -- From here on it does not exist for the person any more; the content stays until no legal hold
  -- covers it.
  closed timestamptz,
  reason text NOT NULL DEFAULT '' CHECK (reason IN ('', 'person', 'retention', 'erasure')),
  request uuid,
  recorded boolean NOT NULL DEFAULT false,
  CONSTRAINT conversation_ends CHECK ((closed IS NULL) = (reason = ''))
);
CREATE INDEX conversation_owner ON conversation (person, area, id);
CREATE INDEX conversation_active ON conversation (active) WHERE closed IS NULL;
CREATE INDEX conversation_closed ON conversation (id) WHERE closed IS NOT NULL;

-- One row for each answer. The numbers are those of the questions; one is missing when the unit ended
-- before its answer was there.
CREATE TABLE turn (
  conversation uuid NOT NULL REFERENCES conversation ON DELETE CASCADE,
  number integer NOT NULL,
  answer uuid NOT NULL UNIQUE,
  run uuid NOT NULL,
  data_class text NOT NULL,
  content bytea NOT NULL,
  -- The originals and statements that the answer cites, so that their deletion finds it (I-09).
  originals uuid[] NOT NULL,
  PRIMARY KEY (conversation, number)
);
CREATE INDEX turn_originals ON turn USING gin (originals);

-- Until when this database knows the endings that are in the evidence chain. A restored one has an
-- older time than the chain (K05 LLD 3.2).
CREATE TABLE replay (
  known timestamptz NOT NULL
);
INSERT INTO replay (known) VALUES (now());
