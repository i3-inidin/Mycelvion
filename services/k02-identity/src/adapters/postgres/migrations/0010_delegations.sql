-- What people let agents do (K02 LLD part 5, 2).
CREATE TABLE delegation (
  id text COLLATE "C" PRIMARY KEY,
  delegator text NOT NULL REFERENCES person,
  agent text COLLATE "C" NOT NULL REFERENCES agent_definition,
  area text NOT NULL,
  scopes text[] NOT NULL,
  reason_code text NOT NULL,
  -- The words of the person, sealed for this row; they and the task go when the person is erased.
  reason_text jsonb,
  task_ref text,
  mode text NOT NULL CHECK (mode IN ('once', 'interactive', 'standing')),
  autonomy text NOT NULL CHECK (autonomy IN ('assist', 'supervised', 'unattended')),
  -- Empty when it began at once.
  valid_from timestamptz,
  expires timestamptz NOT NULL,
  -- Only a standing one is reviewed.
  review_due timestamptz,
  -- The fresh sign-in behind it.
  sign_in_hash text NOT NULL,
  signed_in timestamptz NOT NULL,
  class text NOT NULL,
  methods text[] NOT NULL,
  idm_class text NOT NULL CHECK (idm_class IN ('A', 'B')),
  revoked_at timestamptz,
  revoked_reason text,
  -- The entry of the last change that a person has made.
  evidence_sequence bigint NOT NULL,
  evidence_hash text NOT NULL,
  created timestamptz NOT NULL DEFAULT now(),
  CHECK ((mode = 'standing') = (review_due IS NOT NULL)),
  CHECK ((revoked_at IS NULL) = (revoked_reason IS NULL))
);
CREATE INDEX delegation_delegator ON delegation (delegator, agent);
CREATE INDEX delegation_agent ON delegation (agent);
CREATE INDEX delegation_area ON delegation (area, id);
