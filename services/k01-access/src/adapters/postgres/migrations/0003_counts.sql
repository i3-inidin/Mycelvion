-- What people have asked for in this minute (K01 LLD part 4, 1). The rows of earlier minutes are removed
-- every minute, so nobody can see here when somebody was at work.
CREATE TABLE counted (
  person text NOT NULL,
  client text NOT NULL,
  kind text NOT NULL,
  minute timestamptz NOT NULL,
  amount integer NOT NULL,
  PRIMARY KEY (person, client, kind)
);
