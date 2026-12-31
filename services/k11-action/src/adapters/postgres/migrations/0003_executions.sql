-- Executions of allowed actions (K11 LLD 4).

CREATE TABLE execution (
  id          uuid PRIMARY KEY,
  -- An action token permits one execution, and a declaration has one token at the most.
  declaration uuid NOT NULL UNIQUE REFERENCES declaration ON DELETE CASCADE,
  -- Who has asked for it, and the idempotency key of the request.
  caller      text NOT NULL,
  request     text NOT NULL,
  -- "sending" stands here before the action token is used up, and goes with the outcome.
  state       text NOT NULL CHECK (state IN ('sending', 'done', 'failed', 'blocked', 'unresolved',
    'not_executed', 'unknown')),
  started     timestamptz NOT NULL,
  -- When the instance that sends the action has stopped at the latest.
  until       timestamptz NOT NULL,
  -- What was sent, with its receipt, and what the tool has said. The content is there as a hash.
  record      jsonb NOT NULL,
  -- The parameters, encrypted, as long as a person may have to find out what became of the action.
  parameters  jsonb,
  -- The entry about the outcome in the evidence chain; missing until the chain has taken it.
  evidence    jsonb,
  CONSTRAINT execution_once UNIQUE (caller, request)
);
CREATE INDEX execution_abandoned ON execution (until) WHERE state = 'sending';
