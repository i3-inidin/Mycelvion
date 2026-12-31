-- Sign-ins between the two visits of the browser (K01 LLD part 4, 2). The two values that lead to an
-- attempt are here only as hashes. Its row goes with its first use, or some time after it has expired.
CREATE TABLE attempt (
  state_hash bytea PRIMARY KEY,
  browser_hash bytea NOT NULL,
  content_key text NOT NULL,
  content_wrapped bytea NOT NULL,
  content bytea NOT NULL,
  expires timestamptz NOT NULL
);
CREATE INDEX attempt_expires ON attempt (expires);
