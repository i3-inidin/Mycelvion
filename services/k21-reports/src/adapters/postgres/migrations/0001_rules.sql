-- The rules by which K21 reacts, with every version they had (K21 LLD 2.1). The kind of signals is a
-- part of the content as well.
CREATE TABLE rule (
  id text COLLATE "C" NOT NULL,
  version integer NOT NULL CHECK (version > 0),
  kind text NOT NULL,
  content jsonb NOT NULL,
  state text NOT NULL CHECK (state IN ('active', 'shadow', 'retired')),
  origin text NOT NULL CHECK (origin IN ('product', 'installation', 'proposal')),
  since timestamptz NOT NULL,
  PRIMARY KEY (id, version)
);

-- One version of a rule is in force.
CREATE UNIQUE INDEX rule_in_force ON rule (id) WHERE state <> 'retired';
CREATE INDEX rule_for_kind ON rule (kind) WHERE state <> 'retired';
