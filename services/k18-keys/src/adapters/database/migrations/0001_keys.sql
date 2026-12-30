-- The versions of all keys (K18 LLD 2). The keys themselves are in the key store.
CREATE TABLE keys (
    key          text        NOT NULL,  -- <purpose>/<name>
    version      integer     NOT NULL CHECK (version > 0),
    purpose      text        NOT NULL,
    algorithm    text        NOT NULL,
    store        text        NOT NULL,
    store_id     text        NOT NULL,
    public_key   bytea,
    created      timestamptz NOT NULL,
    active_from  timestamptz NOT NULL,
    replaced_at  timestamptz,
    locked_at    timestamptz,
    destroyed_at timestamptz,
    PRIMARY KEY (key, version),
    UNIQUE (store, store_id)
);

CREATE INDEX keys_published ON keys (purpose)
    WHERE public_key IS NOT NULL AND destroyed_at IS NULL;

-- The journal: one hash chain for each instance (K18 LLD 4.6). The entry is the text that was
-- hashed.
CREATE TABLE journal (
    instance text        NOT NULL,
    sequence bigint      NOT NULL CHECK (sequence > 0),
    time     timestamptz NOT NULL,
    entry    text        NOT NULL,
    hash     text        NOT NULL,
    PRIMARY KEY (instance, sequence)
);

-- A mistake in the program must not change the past. Whoever has the rights of the unit can remove
-- this; what they change then no longer fits the chain and the sections that K13 has.
CREATE FUNCTION keep_journal() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'the journal only grows';
END
$$;

CREATE TRIGGER journal_is_kept BEFORE UPDATE OR DELETE OR TRUNCATE ON journal
    FOR EACH STATEMENT EXECUTE FUNCTION keep_journal();
