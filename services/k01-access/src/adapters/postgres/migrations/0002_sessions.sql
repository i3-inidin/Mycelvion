-- Sessions of people in the web application (K01 LLD part 4, 3). The value in the cookie of the browser is
-- here only as a hash, and the id_token of K02 is sealed. A session that has ended has no row any more.
CREATE TABLE session (
  value_hash bytea PRIMARY KEY,
  -- What K02 calls the session.
  id text NOT NULL UNIQUE,
  person text NOT NULL,
  areas text[] NOT NULL,
  area text NOT NULL,
  signed_in timestamptz NOT NULL,
  identity_key text NOT NULL,
  identity_wrapped bytea NOT NULL,
  identity bytea NOT NULL,
  -- The run of the sign-in, which has the entry about the end of the session as well.
  run text NOT NULL,
  used timestamptz NOT NULL DEFAULT now(),
  ends timestamptz NOT NULL
);
