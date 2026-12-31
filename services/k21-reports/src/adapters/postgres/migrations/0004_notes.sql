-- Who wrote the note on an incident. It is kept only for requests of these people about their own data
-- (K17 LLD 2), and shown to nobody.
ALTER TABLE incident ADD COLUMN author text;
CREATE INDEX incident_of_author ON incident (author) WHERE author IS NOT NULL;
