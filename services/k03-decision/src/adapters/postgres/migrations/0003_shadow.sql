-- What versions in shadow mode have answered beside the rules in force (K03 LLD 5.2). There are only
-- numbers here, nothing about a person or a resource, so a report stays as long as its version.

CREATE TABLE shadow (
  set_name text NOT NULL,
  number bigint NOT NULL,
  since timestamptz NOT NULL,
  compared bigint NOT NULL DEFAULT 0,
  skipped bigint NOT NULL DEFAULT 0,
  PRIMARY KEY (set_name, number),
  FOREIGN KEY (set_name, number) REFERENCES policy_version
);

-- The answers that would have been other ones.
CREATE TABLE shadow_change (
  set_name text NOT NULL,
  number bigint NOT NULL,
  -- The answer of the version.
  allowed boolean NOT NULL,
  action text NOT NULL,
  -- Empty when nothing permits any more.
  rule text NOT NULL,
  count bigint NOT NULL,
  PRIMARY KEY (set_name, number, allowed, action, rule),
  FOREIGN KEY (set_name, number) REFERENCES shadow
);
