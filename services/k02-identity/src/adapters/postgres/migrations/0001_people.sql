-- People of the customer's IDMs under their pseudonyms (K02 LLD 3.2).
CREATE TABLE person (
  pseudonym text PRIMARY KEY,
  issuer text NOT NULL,
  -- The immutable identifier at the IDM. Erasure removes it together with the names.
  subject text,
  state text NOT NULL CHECK (state IN ('active', 'suspended', 'deprovisioned', 'erased')),
  source text NOT NULL CHECK (source IN ('scim', 'jit', 'reconcile')),
  areas text[] NOT NULL,
  -- One sealed document with all names, and the wrapped key that only this person has.
  names_key text,
  names_wrapped bytea,
  names bytea,
  revoked_before timestamptz,
  version bigint NOT NULL,
  created timestamptz NOT NULL DEFAULT now(),
  updated timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT person_subject UNIQUE (issuer, subject),
  CONSTRAINT person_complete CHECK (state = 'erased' OR
    (subject IS NOT NULL AND names_key IS NOT NULL AND names_wrapped IS NOT NULL AND names IS NOT NULL))
);

-- The groups of a person by the IDM's immutable identifiers, never by their names.
CREATE TABLE membership (
  person text NOT NULL REFERENCES person,
  group_id text NOT NULL,
  source text NOT NULL CHECK (source IN ('scim', 'jit', 'reconcile')),
  PRIMARY KEY (person, group_id)
);

-- What was cut off and when (K02 LLD 6.4). A row says the latest time only, so the table has at most
-- one row for everything that ever was cut off.
CREATE TABLE revocation (
  kind text NOT NULL,
  id text NOT NULL,
  revoked_before timestamptz NOT NULL,
  recorded timestamptz NOT NULL DEFAULT clock_timestamp(),
  PRIMARY KEY (kind, id)
);
CREATE INDEX revocation_recorded ON revocation (recorded);
