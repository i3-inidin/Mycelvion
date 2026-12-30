-- Until when an entry of the registry is admitted (K21 LLD 2.3), with the admission that lasts longest.
CREATE TABLE admission (
  entry text COLLATE "C" PRIMARY KEY,
  id text COLLATE "C" NOT NULL UNIQUE,
  ends timestamptz NOT NULL
);

-- An obligation that follows from no incident says itself whose it is.
ALTER TABLE obligation ALTER COLUMN incident DROP NOT NULL;
ALTER TABLE obligation ADD COLUMN content jsonb;
ALTER TABLE obligation ADD CHECK (incident IS NOT NULL OR content IS NOT NULL);
