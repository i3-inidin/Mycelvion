-- Requests with an Idempotency-Key and their answers: a repeat within a day gets the answer of the
-- first request. Key, change and answer belong to one transaction.
CREATE TABLE once (
  caller text NOT NULL,
  operation text NOT NULL,
  key text NOT NULL,
  content text NOT NULL,
  answer bytea,
  created timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (caller, operation, key)
);
CREATE INDEX once_created ON once (created);
