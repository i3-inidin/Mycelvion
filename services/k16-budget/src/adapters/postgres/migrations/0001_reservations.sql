-- Budgets, what counts in them, and what was used (K16 LLD 2). Amounts are millionths of a euro.
-- Texts are empty, not null, when there is nothing to say, e.g. when no agent acts.
CREATE TABLE budget (
  id uuid PRIMARY KEY,
  area text NOT NULL,
  scope text NOT NULL CHECK (scope IN ('area', 'group', 'user', 'agent')),
  subject text NOT NULL,
  amount bigint NOT NULL CHECK (amount >= 0),
  period text NOT NULL CHECK (period IN ('day', 'week', 'month')),
  hard boolean NOT NULL,
  thresholds integer[] NOT NULL,
  CONSTRAINT budget_once UNIQUE (area, scope, subject, period, hard)
);

-- One row for each budget or limit, period and member. The member is the person in a budget of
-- people, a hash of the key values in a limit, and otherwise empty.
CREATE TABLE counter (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  owner uuid NOT NULL,
  starts timestamptz NOT NULL,
  ends timestamptz NOT NULL,
  member text NOT NULL,
  -- The person whom the counter is about, if it is about one.
  person text NOT NULL,
  used bigint NOT NULL DEFAULT 0 CHECK (used >= 0),
  reserved bigint NOT NULL DEFAULT 0 CHECK (reserved >= 0),
  announced integer[] NOT NULL DEFAULT '{}',
  exhausted boolean NOT NULL DEFAULT false,
  -- The first people behind the used amount, no more than a figure needs to be shown.
  people text[] NOT NULL DEFAULT '{}',
  CONSTRAINT counter_once UNIQUE (owner, starts, member)
);
CREATE INDEX counter_ends ON counter (ends);
CREATE INDEX counter_person ON counter (person) WHERE person <> '';

-- What a reservation holds is in three arrays of the same length: counter, name of the limit, and
-- amount or quantity.
CREATE TABLE reservation (
  id uuid PRIMARY KEY,
  component text NOT NULL,
  area text NOT NULL,
  principal text NOT NULL,
  agent text NOT NULL,
  groups text[] NOT NULL,
  task text NOT NULL,
  model text NOT NULL,
  run uuid NOT NULL,
  amount bigint NOT NULL,
  counters bigint[] NOT NULL,
  limits text[] NOT NULL,
  reserved bigint[] NOT NULL,
  state text NOT NULL CHECK (state IN ('open', 'committed', 'released', 'expired')),
  settled text NOT NULL DEFAULT '',
  created timestamptz NOT NULL,
  expires timestamptz NOT NULL,
  ended timestamptz
);
CREATE INDEX reservation_open ON reservation (expires) WHERE state = 'open';
CREATE INDEX reservation_ended ON reservation (ended) WHERE state <> 'open';
CREATE INDEX reservation_principal ON reservation (principal);

-- One row per committed call, with the time of its reservation. Whether a person was behind it stays
-- known when the person is not.
CREATE TABLE usage (
  id uuid PRIMARY KEY,
  at timestamptz NOT NULL,
  area text NOT NULL,
  principal text NOT NULL,
  personal boolean NOT NULL,
  groups text[] NOT NULL,
  agent text NOT NULL,
  task text NOT NULL,
  model text NOT NULL,
  cost bigint NOT NULL,
  calls bigint NOT NULL,
  input_tokens bigint NOT NULL,
  output_tokens bigint NOT NULL,
  run uuid
);
CREATE INDEX usage_area ON usage (area, at);
CREATE INDEX usage_principal ON usage (principal, id);

-- The running period of each length, so that only one instance tells others that it has begun.
CREATE TABLE period (
  length text PRIMARY KEY,
  starts timestamptz NOT NULL
);
