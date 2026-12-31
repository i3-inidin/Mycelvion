-- What the IDM pushes over SCIM (K02 LLD 6.1): the manager of a person, and a way to find somebody by a
-- user name that is here only in sealed form.
ALTER TABLE person ADD COLUMN manager text REFERENCES person, ADD COLUMN user_index bytea;
CREATE INDEX person_user ON person (issuer, user_index);

-- The wrapped data key of the search index, the same for every unit.
CREATE TABLE index_key (
  name text PRIMARY KEY,
  key text NOT NULL,
  wrapped bytea NOT NULL
);
