-- Until when the evidence chain has an end for every question (K05 LLD 2.6). A restored database has an older time,
-- so the questions after it are looked at again.
CREATE TABLE settled (
  known timestamptz NOT NULL
);
INSERT INTO settled (known) VALUES (now());
