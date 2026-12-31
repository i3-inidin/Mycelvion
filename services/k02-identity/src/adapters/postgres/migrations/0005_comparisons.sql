-- The comparisons of the directory with the IDMs (K02 LLD 6.3).

-- Shows whether the names of a person are still the same, without opening them.
ALTER TABLE person ADD COLUMN names_fingerprint bytea;

-- One row for every IDM. Whoever moves the time on makes the comparison, whichever instance it is.
CREATE TABLE comparison (
  issuer text PRIMARY KEY,
  due timestamptz NOT NULL,
  -- The end of the last comparison that did not fail.
  compared timestamptz,
  -- Whether the last one failed, and what an administrator has to know about it.
  failed boolean NOT NULL DEFAULT false,
  notice text NOT NULL DEFAULT ''
);

-- Groups of the configuration that an IDM does not have.
CREATE TABLE missing_group (
  issuer text NOT NULL,
  group_id text NOT NULL,
  since timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (issuer, group_id)
);
