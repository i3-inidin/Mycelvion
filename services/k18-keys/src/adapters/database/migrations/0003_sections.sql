-- The sections of the journal, which K13 takes over as a whole (K18 LLD 4.6). A section goes with
-- its entries.
CREATE TABLE sections (
    id        text        PRIMARY KEY,  -- names the section for K13
    instance  text        NOT NULL,
    first     bigint      NOT NULL CHECK (first > 0),
    last      bigint      NOT NULL CHECK (last >= first),
    last_hash text        NOT NULL,
    time      timestamptz NOT NULL,     -- when its last entry was written
    signature text,                     -- the SignatureSet of K18, as JSON
    evidence  text,                     -- the entry of K13, as <sequence>@<hash>
    UNIQUE (instance, first),
    UNIQUE (instance, last)
);

CREATE INDEX sections_open ON sections (instance, first) WHERE evidence IS NULL;

-- Every chain with its first entry, with the last one that is in a section, and with the last one
-- that K13 has taken over. The chains are few and their entries many, so their names are looked up
-- one after the other.
CREATE VIEW chains AS
WITH RECURSIVE named (instance) AS (
    (SELECT instance FROM journal ORDER BY instance LIMIT 1)
    UNION ALL
    SELECT (SELECT min(journal.instance) FROM journal WHERE journal.instance > named.instance)
    FROM named WHERE named.instance IS NOT NULL
)
SELECT named.instance,
    (SELECT min(sequence) FROM journal WHERE journal.instance = named.instance) AS first,
    coalesce(signed.last, 0) AS signed,
    signed.last_hash AS signed_hash,
    coalesce(taken.last, 0) AS taken
FROM named
    LEFT JOIN LATERAL (
        SELECT last, last_hash FROM sections WHERE sections.instance = named.instance
        ORDER BY last DESC LIMIT 1
    ) AS signed ON true
    LEFT JOIN LATERAL (
        SELECT last FROM sections
        WHERE sections.instance = named.instance AND evidence IS NOT NULL
        ORDER BY last DESC LIMIT 1
    ) AS taken ON true
WHERE named.instance IS NOT NULL;

-- From now on an entry may go when it is 30 days old and K13 has it. The last section of a chain
-- always stays, because the chain goes on after it.
CREATE FUNCTION keep_entry() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' AND OLD.time < now() - interval '720 hours' AND EXISTS (
        SELECT FROM sections WHERE sections.instance = OLD.instance
            AND sections.first > OLD.sequence AND sections.evidence IS NOT NULL
    ) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'the journal only grows';
END
$$;

DROP TRIGGER journal_is_kept ON journal;

CREATE TRIGGER entry_is_kept BEFORE UPDATE OR DELETE ON journal
    FOR EACH ROW EXECUTE FUNCTION keep_entry();

CREATE TRIGGER journal_is_kept BEFORE TRUNCATE ON journal
    FOR EACH STATEMENT EXECUTE FUNCTION keep_journal();
