-- Policy sets of areas and their versions (K03 LLD 5.2). The shipped sets are part of the program.

-- A name belongs to one area for good, also when every version of the set was rejected.
CREATE TABLE policy_set (
  name text PRIMARY KEY,
  area text NOT NULL
);

-- What was proposed never changes; the state and what follows it say what has happened to it. The
-- texts of people, content and justification, are JSON, because PostgreSQL takes no NUL character.
CREATE TABLE policy_version (
  set_name text NOT NULL REFERENCES policy_set,
  number bigint NOT NULL CHECK (number > 0),
  hash text NOT NULL,
  based_on bigint NOT NULL,
  co_determination boolean NOT NULL,
  content text NOT NULL,
  proposed_by text NOT NULL,
  state text NOT NULL CHECK (state IN ('proposed', 'approved', 'shadow', 'active', 'superseded', 'rejected')),
  approved_by text NOT NULL,
  justification text NOT NULL,
  changed timestamptz NOT NULL,
  -- The entry of the last change as <sequence>@<hash>.
  evidence text NOT NULL,
  PRIMARY KEY (set_name, number)
);
-- One version of a set is in force at a time.
CREATE UNIQUE INDEX policy_version_active ON policy_version (set_name) WHERE state = 'active';
