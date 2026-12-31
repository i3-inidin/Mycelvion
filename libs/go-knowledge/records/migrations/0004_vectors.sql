-- The vectors of passages: all of a generation come from one model, and they are made by workers of their
-- own (K09 LLD 2.1 and 3.1).
ALTER TABLE generation
  -- Empty as long as the generation has no vectors.
  ADD COLUMN model text NOT NULL DEFAULT '',
  -- How many numbers a vector of this model has.
  ADD COLUMN dimensions integer NOT NULL DEFAULT 0;

DROP INDEX job_due;
CREATE INDEX job_due ON job (kind, due) WHERE NOT given_up;
