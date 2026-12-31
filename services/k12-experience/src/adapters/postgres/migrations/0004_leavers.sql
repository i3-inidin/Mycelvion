-- People who have left, as long as they have a personal store (K12 LLD 3.6).
CREATE TABLE personal.leaver (
  person text PRIMARY KEY REFERENCES personal.store ON DELETE CASCADE,
  since timestamptz NOT NULL,
  -- Stands for the end of the store in the evidence chain and in K18.
  process uuid NOT NULL
);
