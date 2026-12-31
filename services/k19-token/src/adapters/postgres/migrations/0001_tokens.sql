-- Tokens, what ends them, and the epoch (K19 LLD 7).

-- The one row orders revocations and tokens under way: a revocation locks it alone, a token that enters
-- or leaves the ledger locks it together with others.
CREATE TABLE ledger (
  only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
  epoch    bigint NOT NULL DEFAULT 0,
  -- Number of the last revocation.
  number   bigint NOT NULL DEFAULT 0
);
INSERT INTO ledger DEFAULT VALUES;

CREATE TABLE token (
  id         uuid PRIMARY KEY,
  plan       uuid NOT NULL,
  step       integer NOT NULL,
  attempt    integer NOT NULL,
  state      text NOT NULL CHECK (state IN ('reserved', 'consumed', 'invalid')),
  reason     text NOT NULL DEFAULT '',
  -- Whether the token has left K19.
  has_left   boolean NOT NULL DEFAULT false,
  expires    timestamptz NOT NULL,
  -- What the token says. The token itself is never stored.
  claims     json NOT NULL,
  -- The key it was signed with.
  key        text NOT NULL DEFAULT '',
  -- Hashes of the idempotency key with who used it, and of the request.
  request    text NOT NULL,
  content    text NOT NULL,
  run        uuid NOT NULL,
  -- Everything by which it can be revoked, as <scope>:<target>.
  reaches    text[] NOT NULL,
  -- Number of the last revocation when it was asked for, and times of access token and sign-in.
  seen       bigint NOT NULL,
  authorized timestamptz NOT NULL,
  signed_in  timestamptz NOT NULL
);
CREATE UNIQUE INDEX token_request ON token (request);
-- An attempt has one token that is open or has left (LLD 3.2).
CREATE UNIQUE INDEX token_attempt ON token (plan, step, attempt) WHERE has_left OR state = 'reserved';
CREATE INDEX token_reaches ON token USING gin (reaches) WHERE state = 'reserved';
CREATE INDEX token_expires ON token (expires);

CREATE TABLE revocation (
  number bigint PRIMARY KEY,
  reach  text NOT NULL,
  -- Cut-off of K02; without one it ends what was asked for before it.
  before timestamptz,
  reason text NOT NULL,
  -- The event it comes from. The same event has no effect a second time.
  event  uuid UNIQUE,
  taken  timestamptz NOT NULL
);
CREATE INDEX revocation_reach ON revocation (reach);
CREATE INDEX revocation_taken ON revocation (taken);
