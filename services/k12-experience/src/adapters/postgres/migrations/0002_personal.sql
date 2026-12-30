-- What people want to be remembered (K12 LLD 2.3). Everything about an entry is sealed with the data key
-- of its store, which K18 unwraps only for the person. What shows is a pseudonym and how many entries
-- there are since when.

CREATE SCHEMA personal;

CREATE TABLE personal.store (
    person  text PRIMARY KEY,
    key     text NOT NULL,
    wrapped bytea NOT NULL
);

CREATE TABLE personal.entry (
    id      uuid PRIMARY KEY,
    person  text NOT NULL REFERENCES personal.store ON DELETE CASCADE,
    request text NOT NULL,
    sealed  bytea NOT NULL,
    CONSTRAINT entry_once UNIQUE (person, request)
);
