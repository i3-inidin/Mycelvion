-- Finds the versions that need a successor (K18 LLD 4.7): only the newest one of each key has none.
CREATE INDEX keys_newest ON keys (purpose, active_from)
    WHERE replaced_at IS NULL AND destroyed_at IS NULL;
