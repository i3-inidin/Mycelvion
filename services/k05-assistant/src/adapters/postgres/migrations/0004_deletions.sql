-- What K09 has deleted lately (K05 LLD 3.4): originals and statements that no kept answer may cite any more.
CREATE TABLE deleted (
  object uuid PRIMARY KEY,
  -- When this database has learnt of it.
  learnt timestamptz NOT NULL
);

-- The number of the last deletion of K09 that this database knows. A restored one goes on from an older one.
CREATE TABLE deletion_log (
  reached bigint NOT NULL
);
INSERT INTO deletion_log (reached) VALUES (0);
