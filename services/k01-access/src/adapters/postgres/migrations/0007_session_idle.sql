-- How long a session waits for the next token (K01 LLD part 4, 3). K02 says it with every token.
--
-- The version before this one runs beside it on the same database (K18 LLD 6.1). It does not know the column
-- and counts 30 minutes for every session, so that is the default. A later version can take the default
-- away; nothing else has to follow. `used` is from now on the time at which K01 asked for the last token of
-- K02. The version before writes it with every request, which is never earlier.
ALTER TABLE session ADD COLUMN idle_seconds integer NOT NULL DEFAULT 1800;
