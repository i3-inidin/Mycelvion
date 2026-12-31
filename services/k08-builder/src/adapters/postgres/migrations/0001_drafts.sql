-- Drafts with their definitions and test sets (K08 LLD 2, 3 and 7). The identifiers sort by the time at which
-- a draft was begun, byte by byte.
CREATE TABLE draft (
  id text COLLATE "C" PRIMARY KEY,
  -- The entry of K04 to which the draft belongs, and its area.
  entry text NOT NULL,
  area text NOT NULL,
  -- Empty for a draft that did not begin with a template.
  template text NOT NULL,
  revision integer NOT NULL CHECK (revision > 0),
  state_hash text NOT NULL,
  -- Canonical JSON (RFC 8785). As text, because its hash is that of exactly these bytes.
  manifest text NOT NULL,
  manifest_hash text NOT NULL,
  suite text NOT NULL,
  created timestamptz NOT NULL,
  updated timestamptz NOT NULL,
  -- The version that the draft has become, empty before.
  published text NOT NULL
);

CREATE INDEX draft_entry ON draft (entry, id);
