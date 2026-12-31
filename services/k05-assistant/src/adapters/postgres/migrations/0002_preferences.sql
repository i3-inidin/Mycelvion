-- The entries of the personal memory (K12) that an answer has followed. K12 needs them when the person rates
-- the answer (K05 LLD 4).
ALTER TABLE turn ADD COLUMN preferences uuid[] NOT NULL DEFAULT '{}';
