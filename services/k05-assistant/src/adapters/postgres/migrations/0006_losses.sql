-- Why no kept answer may cite it any more (K05 LLD 3.4): it can also be a statement that was rejected or replaced.
-- Until now there were only deletions.
ALTER TABLE deleted ADD COLUMN reason text NOT NULL DEFAULT 'source_deleted'
  CHECK (reason IN ('source_deleted', 'statement_ended'));

-- The originals and statements of an answer that K09 does not know, e.g. after a restore. Nothing is taken out of
-- the answer for that; what rests on them is only not given out as long as they stand here.
ALTER TABLE turn ADD COLUMN withheld uuid[] NOT NULL DEFAULT '{}';
CREATE INDEX turn_withheld ON turn (answer) WHERE withheld <> '{}';
