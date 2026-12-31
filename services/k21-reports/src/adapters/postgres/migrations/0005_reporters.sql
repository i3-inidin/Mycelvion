-- Who reported something. It is kept only for requests of these people about their own data (K17 LLD 2),
-- and shown to nobody.
ALTER TABLE signal ADD COLUMN reporter text;
CREATE INDEX signal_of_reporter ON signal (reporter) WHERE reporter IS NOT NULL;
