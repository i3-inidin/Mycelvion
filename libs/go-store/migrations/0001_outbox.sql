-- Messages that belong to a change of this database and are sent after it: entries of the evidence
-- chain and events (K02 LLD 7.2). A row is deleted as soon as its message is sent.
CREATE TABLE outbox (
  sequence bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  id uuid NOT NULL UNIQUE,
  kind text NOT NULL,
  content bytea NOT NULL,
  created timestamptz NOT NULL DEFAULT now()
);
