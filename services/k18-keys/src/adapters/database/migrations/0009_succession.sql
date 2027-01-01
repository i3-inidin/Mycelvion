-- Every version follows one other version of its key, or none (0), and only one version can follow it
-- (K18 LLD 4.7). Two instances that create the next one at the same moment can give it different
-- numbers, so the number alone does not keep them apart.
ALTER TABLE keys ADD COLUMN follows integer;

UPDATE keys SET follows = known.before
FROM (
    SELECT key, version,
        coalesce(lag(version) OVER (PARTITION BY key ORDER BY version), 0) AS before
    FROM keys
) AS known
WHERE keys.key = known.key AND keys.version = known.version;

ALTER TABLE keys
    ALTER COLUMN follows SET NOT NULL,
    ADD CONSTRAINT keys_follow CHECK (follows >= 0 AND follows < version),
    ADD CONSTRAINT keys_succession UNIQUE (key, follows);

-- Every instance looks once a minute whether the highest number is ahead of the clock.
CREATE INDEX keys_by_version ON keys (version);
