-- Whether something has changed about the models that K10 lets K09 use (K09 LLD 3.1): how often, as far as K09
-- has heard, and from when on everybody decides by the last change.
CREATE TABLE model_choice (
  only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
  change   bigint NOT NULL DEFAULT 1,
  settled  timestamptz NOT NULL DEFAULT now()
);
INSERT INTO model_choice DEFAULT VALUES;
-- Work whose vectors no model was allowed to make. It gets its next turn with the next change.
ALTER TABLE job ADD COLUMN refused boolean NOT NULL DEFAULT false;
CREATE INDEX job_refused ON job (kind) WHERE refused;
