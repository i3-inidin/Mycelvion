-- Sessions of people at the units of K01 (K02 LLD part 4, 4). A session that was ended has no row any
-- more; one that ended by itself goes some time later.
CREATE TABLE session (
  id text PRIMARY KEY,
  person text NOT NULL REFERENCES person,
  client text NOT NULL,
  scope text[] NOT NULL,
  signed_in timestamptz NOT NULL,
  -- The code that has begun the session: when it comes again, the session ends.
  code_hash bytea NOT NULL UNIQUE,
  used timestamptz NOT NULL DEFAULT now(),
  ends timestamptz NOT NULL
);
CREATE INDEX session_ends ON session (ends);
