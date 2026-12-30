-- Values that the browser of a person carries through a sign-in (K02 LLD part 4, 3). Only their hashes are
-- here. A value is good once: its row goes with its first use, or some time after it has expired.
CREATE TABLE ticket (
  kind text NOT NULL CHECK (kind IN ('request', 'attempt', 'code')),
  value_hash bytea NOT NULL,
  content bytea NOT NULL,
  expires timestamptz NOT NULL,
  PRIMARY KEY (kind, value_hash)
);
CREATE INDEX ticket_expires ON ticket (expires);
