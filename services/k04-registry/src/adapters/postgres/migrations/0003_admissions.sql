-- The admissions of the versions (K04 LLD 2 and 3).
CREATE TABLE admission (
  id text COLLATE "C" PRIMARY KEY,
  entry text COLLATE "C" NOT NULL,
  major integer NOT NULL,
  minor integer NOT NULL,
  patch integer NOT NULL,
  area text NOT NULL,
  -- Canonical JSON (RFC 8785), exactly the text under the hash in the evidence chain.
  limits text NOT NULL,
  -- The last day (UTC).
  valid_until date NOT NULL,
  state text NOT NULL CHECK (state IN
    ('proposed', 'admitted', 'suspended', 'revalidation', 'expired', 'revoked', 'rejected', 'superseded')),
  -- That of the manifest.
  hash text NOT NULL,
  requested_by text NOT NULL,
  requested timestamptz NOT NULL,
  -- Empty or null until somebody has decided, and as long as there is nothing to say.
  reviewer text NOT NULL,
  decided timestamptz,
  inherited_from text NOT NULL,
  reason text NOT NULL,
  incident text NOT NULL,
  changed timestamptz NOT NULL,
  -- The proof of the last change; zero and empty until it is written.
  evidence_sequence bigint NOT NULL DEFAULT 0,
  evidence_hash text NOT NULL DEFAULT '',
  FOREIGN KEY (entry, major, minor, patch) REFERENCES version (entry, major, minor, patch)
);

-- One admission of an entry counts in an area, and nobody asks twice for the same one.
CREATE UNIQUE INDEX admission_in_force ON admission (entry, area)
  WHERE state IN ('admitted', 'suspended', 'revalidation');
CREATE UNIQUE INDEX admission_proposed ON admission (entry, major, minor, patch, area) WHERE state = 'proposed';

CREATE INDEX admission_area ON admission (area, id);
CREATE INDEX admission_entry ON admission (entry, id);
