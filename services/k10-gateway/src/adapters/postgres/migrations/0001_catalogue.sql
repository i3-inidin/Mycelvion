-- The catalogue of K10 (K10 LLD 5). An entry is the document of the contract k10.model.v1, with its
-- revision. Nothing is ever deleted, because evidence refers to it.
CREATE TABLE provider (
  id text PRIMARY KEY,
  entry jsonb NOT NULL,
  changed timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE model (
  id text PRIMARY KEY,
  provider text NOT NULL REFERENCES provider,
  -- Quality results belong to a version; empty when the model has none.
  version text NOT NULL,
  entry jsonb NOT NULL,
  changed timestamptz NOT NULL DEFAULT now()
);

-- Results of the test sets. The newest one per task type counts for the current version of a model.
CREATE TABLE quality_score (
  model text NOT NULL REFERENCES model,
  version text NOT NULL,
  task text NOT NULL,
  measured timestamptz NOT NULL,
  entry jsonb NOT NULL,
  PRIMARY KEY (model, version, task, measured)
);

-- The rules of an area change together; evidence names them by area and revision.
CREATE TABLE routing_rule (
  area text PRIMARY KEY,
  revision integer NOT NULL CHECK (revision > 0),
  rules jsonb NOT NULL,
  changed timestamptz NOT NULL DEFAULT now()
);
