-- Step tokens of agents that were used (ADR-0020). Each of them counts once.
CREATE TABLE step_token (
  id text PRIMARY KEY,
  expires timestamptz NOT NULL
);

CREATE INDEX step_token_expires ON step_token (expires);
