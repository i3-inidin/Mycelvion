-- Until when the evidence chain has an end for every call to a model (K10 LLD 3.6). A restored database has an older
-- time, so the calls after it are looked at again. It begins an hour back, because a time that is newer than a look
-- can leave behind means that a clock has gone back.
CREATE TABLE settled (
  known timestamptz NOT NULL
);
INSERT INTO settled (known) VALUES (now() - interval '1 hour');
