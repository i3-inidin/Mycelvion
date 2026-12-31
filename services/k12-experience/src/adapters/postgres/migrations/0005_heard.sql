-- When what K02 last said about a person with a personal store became true there (K12 LLD 3.6). An older
-- event that comes again then changes nothing. It stays when the person comes back.
CREATE TABLE personal.heard (
  person text PRIMARY KEY REFERENCES personal.store ON DELETE CASCADE,
  said timestamptz NOT NULL
);

INSERT INTO personal.heard (person, said) SELECT person, since FROM personal.leaver;
