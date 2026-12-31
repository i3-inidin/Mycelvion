-- How the instances of the unit agree on the rules in force (K03 LLD 5.3).

ALTER TABLE policy_version
  -- The signature of K03 as JSON, from the activation of the version on; empty before.
  ADD COLUMN signature text NOT NULL DEFAULT '';

-- The plan has one row. Whoever reads or changes it locks it, so instances that join, load or leave and
-- the step that changes the rules come one after the other.
CREATE TABLE rollout (
  single boolean PRIMARY KEY DEFAULT true CHECK (single),
  -- How often the rules of an area have changed.
  generation bigint NOT NULL,
  -- What every instance has to load beside the rules in force; the ID is empty when there is nothing.
  preparation text NOT NULL,
  set_name text NOT NULL,
  number bigint NOT NULL,
  until timestamptz NOT NULL
);
INSERT INTO rollout (generation, preparation, set_name, number, until) VALUES (0, '', '', 0, now());

-- The instances that answer questions, and the rules they answer with.
CREATE TABLE instance (
  id text PRIMARY KEY,
  seen timestamptz NOT NULL,
  generation bigint NOT NULL,
  -- The last preparation it has loaded.
  prepared text NOT NULL
);

-- Events about changed rules. They leave when every instance decides with these rules.
CREATE TABLE announcement (
  sequence bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  id text NOT NULL,
  kind text NOT NULL,
  content bytea NOT NULL
);
