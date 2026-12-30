-- What is registered (K04 LLD 2). The identifiers sort by the time of the registration, byte by byte.
CREATE TABLE entry (
  id text COLLATE "C" PRIMARY KEY,
  kind text NOT NULL
    CHECK (kind IN ('agent', 'tool', 'skill', 'knowledge_space', 'model', 'app', 'workflow')),
  subject text NOT NULL,
  name text NOT NULL,
  area text NOT NULL,
  owner text NOT NULL,
  responsible text NOT NULL,
  purpose text NOT NULL,
  risk_class text NOT NULL CHECK (risk_class IN ('minimal', 'limited', 'high')),
  -- Empty without a cost reference.
  cost_ref text NOT NULL,
  state text NOT NULL CHECK (state IN ('active', 'retired')),
  created timestamptz NOT NULL
);

-- One active entry stands for a subject in its area (K04 LLD 2.3).
CREATE UNIQUE INDEX entry_subject ON entry (kind, subject, area) WHERE state = 'active';
