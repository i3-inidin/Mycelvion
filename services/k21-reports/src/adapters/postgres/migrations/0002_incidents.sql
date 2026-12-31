-- Incidents, the signals behind them and what follows from them (K21 LLD 2 and 3). A content has the form
-- of contract k21.incidents.v1; a column repeats only what the unit looks for. Identifiers sort by time,
-- byte by byte.
CREATE TABLE incident (
  id text COLLATE "C" PRIMARY KEY,
  -- What its signals have in common: their kind and what they are about.
  group_key text NOT NULL,
  -- Without its consequences, the rules that watch and its last proof.
  content jsonb NOT NULL,
  state text NOT NULL GENERATED ALWAYS AS (content ->> 'state') STORED
);
CREATE INDEX incident_of_group ON incident (group_key, id DESC);

CREATE TABLE signal (
  id text COLLATE "C" PRIMARY KEY,
  incident text COLLATE "C" NOT NULL REFERENCES incident,
  group_key text NOT NULL,
  time timestamptz NOT NULL,
  content jsonb NOT NULL
);
CREATE INDEX signal_of_group ON signal (group_key, time DESC);
CREATE INDEX signal_of_incident ON signal (incident, time DESC);

CREATE TABLE consequence (
  id text COLLATE "C" PRIMARY KEY,
  incident text COLLATE "C" NOT NULL REFERENCES incident,
  content jsonb NOT NULL,
  state text NOT NULL GENERATED ALWAYS AS (content ->> 'state') STORED
);
CREATE INDEX consequence_of_incident ON consequence (incident);

-- The versions of rules that applied to an incident. Those that only watch would have.
CREATE TABLE incident_rule (
  incident text COLLATE "C" NOT NULL REFERENCES incident,
  rule text COLLATE "C" NOT NULL,
  active boolean NOT NULL,
  PRIMARY KEY (incident, rule)
);
CREATE INDEX incident_of_rule ON incident_rule (rule);

-- The last entry of the evidence chain about an incident. It has a table of its own, so that proving and
-- taking signals never wait for each other.
CREATE TABLE proof (
  incident text COLLATE "C" PRIMARY KEY REFERENCES incident,
  reference jsonb NOT NULL
);
