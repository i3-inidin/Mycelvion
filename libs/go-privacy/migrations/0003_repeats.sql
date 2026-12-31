-- After a restore the database can have what was erased since the backup (K17 LLD 3.6). Until when it has every
-- erasure that the component has confirmed; no row means that nobody has compared it with K17 yet.
CREATE TABLE privacy_complete (
  single boolean PRIMARY KEY DEFAULT true CHECK (single),
  until timestamptz NOT NULL
);
-- Since when the component knows that it has to carry out this erasure again; NULL for all others.
ALTER TABLE privacy_request ADD COLUMN repeats timestamptz;
