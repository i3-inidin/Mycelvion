-- The versions of the entries (K04 LLD 2). A row never changes.
CREATE TABLE version (
  entry text COLLATE "C" NOT NULL REFERENCES entry (id),
  major integer NOT NULL,
  minor integer NOT NULL,
  patch integer NOT NULL,
  -- Canonical JSON (RFC 8785), exactly the text under the hash.
  manifest text NOT NULL,
  manifest_hash text NOT NULL,
  -- Empty without a note, and without a run of K08.
  note text NOT NULL,
  origin text NOT NULL CHECK (origin IN ('human', 'generated', 'marketplace', 'external')),
  test_run text NOT NULL,
  created timestamptz NOT NULL,
  created_by text NOT NULL,
  PRIMARY KEY (entry, major, minor, patch)
);
