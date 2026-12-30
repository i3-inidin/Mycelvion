-- Attempts of plan steps, declarations and referrals (K11 LLD 3.1, 3.4 and 3.5).

CREATE TABLE attempt (
  plan    uuid NOT NULL,
  step    integer NOT NULL,
  number  integer NOT NULL,
  -- The step token by which K11 knows the attempt, and when it ends.
  token   uuid NOT NULL,
  expires timestamptz NOT NULL,
  -- How the attempt has ended; missing as long as it can be used.
  ending  jsonb,
  PRIMARY KEY (plan, step, number)
);
CREATE INDEX attempt_expires ON attempt (expires) WHERE ending IS NULL;

CREATE TABLE referral (
  id      uuid PRIMARY KEY,
  area    text NOT NULL,
  -- Hash of everything that a confirmation is bound to.
  bound   text NOT NULL,
  state   text NOT NULL CHECK (state IN ('pending', 'confirmed', 'rejected', 'expired')),
  -- Whether an action token rests on the confirmation.
  used    boolean NOT NULL DEFAULT false,
  created timestamptz NOT NULL,
  expires timestamptz NOT NULL,
  record  jsonb NOT NULL,
  -- What the person sees of the action, encrypted: its parameters and the facts about them.
  content jsonb NOT NULL
);
CREATE INDEX referral_bound ON referral (bound) WHERE state IN ('pending', 'confirmed');
CREATE INDEX referral_waiting ON referral (area, created) WHERE state = 'pending';

CREATE TABLE declaration (
  id       uuid PRIMARY KEY,
  plan     uuid NOT NULL,
  step     integer NOT NULL,
  number   integer NOT NULL,
  -- Who has declared, and the idempotency key of the request.
  caller   text NOT NULL,
  request  text NOT NULL,
  run      uuid NOT NULL,
  created  timestamptz NOT NULL,
  state    text NOT NULL CHECK (state IN ('open', 'allowed', 'denied', 'referred', 'confirmed', 'rejected',
    'executed', 'withdrawn', 'expired')),
  -- How often somebody has begun to decide it, and when whoever does it now has stopped at the latest.
  round    integer NOT NULL,
  until    timestamptz NOT NULL,
  referral uuid REFERENCES referral,
  -- What was declared and decided. The parameters are there as a hash.
  record   jsonb NOT NULL,
  -- The action token, encrypted.
  token    jsonb,
  FOREIGN KEY (plan, step, number) REFERENCES attempt,
  CONSTRAINT declaration_once UNIQUE (caller, request)
);
CREATE INDEX declaration_attempt ON declaration (plan, step, number);
CREATE INDEX declaration_run ON declaration (run, created);
CREATE INDEX declaration_referral ON declaration (referral) WHERE referral IS NOT NULL;
