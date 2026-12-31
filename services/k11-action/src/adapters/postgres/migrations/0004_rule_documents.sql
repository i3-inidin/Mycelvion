-- Versions of rule documents (K11 LLD 3.2).

CREATE TABLE rule_document (
  id        text NOT NULL,
  version   integer NOT NULL,
  -- The only area in which the rule applies; empty for a rule of the product, which applies everywhere.
  area      text NOT NULL,
  state     text NOT NULL
    CHECK (state IN ('proposed', 'approved', 'shadow', 'active', 'superseded', 'rejected')),
  changed   timestamptz NOT NULL,
  hash      text NOT NULL,
  -- What the version says, with its tests, in the form of k11.rulebook.v1.
  content   jsonb NOT NULL,
  -- Both signatures; there as soon as the version has been in force.
  signature jsonb,
  -- The entry about the version coming into force; missing until the evidence chain has it.
  evidence  jsonb,
  PRIMARY KEY (id, version)
);
CREATE UNIQUE INDEX rule_in_force ON rule_document (id) WHERE state = 'active';
