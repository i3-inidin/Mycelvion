-- How far K12 has followed the deletion log of K09 (K12 LLD 3.5). There is one row.
CREATE TABLE comparison (
  single boolean PRIMARY KEY DEFAULT true CHECK (single),
  -- The numbers of the last deletion in the log, at the comparison before the last one and at the last one.
  previous bigint NOT NULL,
  latest bigint NOT NULL,
  done timestamptz NOT NULL
);
