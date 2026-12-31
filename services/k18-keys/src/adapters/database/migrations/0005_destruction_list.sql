-- What a database that was put back does not know: keys that were destroyed after its backup (K18
-- LLD 2 and 6.2). The evidence chain has no names of keys, only the hash of every reference.
ALTER TABLE keys ADD COLUMN reference_hash text NOT NULL GENERATED ALWAYS AS
    ('sha256:' || encode(sha256((key || '@' || version::text)::bytea), 'hex')) STORED;

CREATE UNIQUE INDEX keys_by_hash ON keys (reference_hash);

CREATE TABLE destruction_list (
    reference_hash text NOT NULL,
    certificate    text NOT NULL,  -- of the destruction that this database has lost
    subject        text NOT NULL,  -- ring or key
    reason         text NOT NULL,
    -- A version can be destroyed, come back and be destroyed for another reason. All of that stays
    -- here, and an end of the data of a whole ring counts more than the rest.
    ends_ring      boolean NOT NULL GENERATED ALWAYS AS
        (subject = 'ring' AND reason IN ('data_subject_erasure', 'retention_end')) STORED,
    PRIMARY KEY (reference_hash, certificate)
);

-- What this database says about itself. It goes back together with the database: the next comparison
-- begins where the last one was, and a unit that starts sees whether the database was just in use.
CREATE TABLE comparison (
    one     boolean     PRIMARY KEY DEFAULT true CHECK (one),
    until   timestamptz NOT NULL,  -- up to when the evidence chain was compared with it
    running timestamptz NOT NULL   -- when an instance whose keys all work has used it last
);
