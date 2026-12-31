-- Agents and their reviews (K02 LLD 3.2 and part 5).
CREATE TABLE agent_definition (
  pseudonym text COLLATE "C" PRIMARY KEY,
  area text NOT NULL,
  name text NOT NULL,
  owner text NOT NULL REFERENCES person,
  responsible text NOT NULL REFERENCES person,
  autonomy_ceiling text NOT NULL CHECK (autonomy_ceiling IN ('assist', 'supervised', 'unattended')),
  -- In seconds.
  max_runtime integer NOT NULL CHECK (max_runtime > 0),
  allowed_scopes text[] NOT NULL,
  -- The entry of the agent in the registry; a draft may have none.
  admission_ref text,
  state text NOT NULL CHECK (state IN ('draft', 'active', 'suspended', 'retired')),
  qualification_due timestamptz NOT NULL,
  -- Empty as long as the agent was never active.
  oversight_due timestamptz,
  revoked_before timestamptz,
  revision bigint NOT NULL,
  -- The entry of the last change in the evidence chain; every change sets it before it takes effect.
  evidence_sequence bigint NOT NULL DEFAULT 0,
  evidence_hash text NOT NULL DEFAULT '',
  created timestamptz NOT NULL DEFAULT now(),
  updated timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT agent_registered CHECK (state <> 'active' OR admission_ref IS NOT NULL)
);
-- A name is free again when its agent is retired.
CREATE UNIQUE INDEX agent_name ON agent_definition (area, name) WHERE state <> 'retired';
CREATE INDEX agent_owner ON agent_definition (owner);
CREATE INDEX agent_responsible ON agent_definition (responsible);

-- What people have found out about agents (EU AI Act, Art. 14 and 26).
CREATE TABLE oversight_review (
  id text PRIMARY KEY,
  agent text COLLATE "C" NOT NULL REFERENCES agent_definition,
  reviewer text NOT NULL REFERENCES person,
  kind text NOT NULL CHECK (kind IN ('qualification', 'oversight')),
  result text NOT NULL CHECK (result IN ('passed', 'conditions', 'failed')),
  -- Empty after a failed review.
  next_due timestamptz,
  time timestamptz NOT NULL,
  evidence_sequence bigint NOT NULL,
  evidence_hash text NOT NULL
);
CREATE INDEX oversight_review_agent ON oversight_review (agent, time);
