-- Which incidents have had an admission tested again, and what K08 has found (K04 LLD 3.2). An incident
-- does that once.
CREATE TABLE revalidation (
  admission text COLLATE "C" NOT NULL REFERENCES admission (id),
  -- The incident of K21.
  cause text COLLATE "C" NOT NULL,
  -- What K08 has reported last; empty and null until it has.
  run text NOT NULL DEFAULT '',
  result text NOT NULL DEFAULT '' CHECK (result IN ('', 'passed', 'failed')),
  reported timestamptz,
  PRIMARY KEY (admission, cause)
);
