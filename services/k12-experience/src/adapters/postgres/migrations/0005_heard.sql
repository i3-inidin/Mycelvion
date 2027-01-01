-- When K12 has heard by its own clock that somebody has left (K12 LLD 3.6). The clock of K02 can be wrong. When
-- the notes that are there already were heard is not known, so their time begins now.
ALTER TABLE personal.leaver ADD COLUMN heard timestamptz NOT NULL DEFAULT now();
