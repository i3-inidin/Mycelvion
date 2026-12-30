-- Run records and the feedback about them (K12 LLD 2.1 and 4). People are here only as keyed hashes, so
-- whoever reads these tables without the keys in K18 learns no pseudonym. Texts are empty, not null,
-- when there is nothing to say. What is null has been taken away on an erasure request.

-- The keys of the hashes, one for each area and calendar year, sealed under k12.data.
CREATE TABLE hash_key (
  area text NOT NULL,
  year integer NOT NULL,
  sealed jsonb NOT NULL,
  PRIMARY KEY (area, year)
);

-- The pseudonym behind each hash, sealed. It is opened only to ask K17 whether a legal hold covers the
-- person before something of them is deleted (LLD 3.6).
CREATE TABLE holder (
  area text NOT NULL,
  year integer NOT NULL,
  hash bytea NOT NULL,
  pseudonym jsonb NOT NULL,
  PRIMARY KEY (area, year, hash),
  FOREIGN KEY (area, year) REFERENCES hash_key
);

CREATE TABLE record (
  id uuid PRIMARY KEY,
  recorded timestamptz NOT NULL,
  sender text NOT NULL,
  area text NOT NULL,
  year integer NOT NULL,
  task text NOT NULL,
  route text NOT NULL,
  -- Taken from the parts, for the reports: how the run ended for the sender, and where content came from.
  ending text NOT NULL,
  sources text[] NOT NULL,
  -- What the evaluation makes of the run (LLD 3.3, stage 2).
  outcome text NOT NULL DEFAULT 'unknown'
    CHECK (outcome IN ('success', 'failure', 'corrected', 'abandoned', 'unknown')),
  tool_versions jsonb,
  parts jsonb NOT NULL,
  -- The originals and statements that the parts name, to find them when K09 deletes one.
  objects uuid[] NOT NULL,
  entries_used uuid[] NOT NULL,
  personal boolean NOT NULL,
  principal bytea,
  agent text NOT NULL,
  run uuid,
  request text,
  content bytea,
  evidence text NOT NULL,
  CONSTRAINT record_once UNIQUE (sender, request),
  FOREIGN KEY (area, year, principal) REFERENCES holder
);
CREATE INDEX record_run ON record (run);
CREATE INDEX record_principal ON record (area, year, principal);
CREATE INDEX record_recorded ON record (area, recorded);
CREATE INDEX record_objects ON record USING gin (objects);

-- Every feedback of the person about the run of a record. Only the latest one counts; the earlier ones
-- are there to recognise a repeat, without the words of the person.
CREATE TABLE feedback (
  record uuid NOT NULL REFERENCES record ON UPDATE CASCADE ON DELETE CASCADE,
  given timestamptz NOT NULL,
  latest boolean NOT NULL,
  class text NOT NULL CHECK (class IN ('helpful', 'wrong', 'incomplete', 'outdated')),
  answer uuid,
  -- The words of the person, sealed under k12.data.
  correction jsonb,
  entries_used uuid[] NOT NULL,
  request text,
  content bytea,
  evidence text NOT NULL,
  CONSTRAINT feedback_once UNIQUE (record, request)
);
CREATE UNIQUE INDEX feedback_latest ON feedback (record) WHERE latest;
