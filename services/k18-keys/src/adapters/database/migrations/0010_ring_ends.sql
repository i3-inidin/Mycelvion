-- When the data of a ring ends, this holds for all its versions up to a number, also for those that
-- this database does not know (K18 LLD 4.8). A restore can have lost them, and a later one can bring
-- them back.
ALTER TABLE destructions ADD COLUMN until integer CHECK (until >= 0);

CREATE INDEX destructions_of_rings ON destructions (key) WHERE until IS NOT NULL;

-- The evidence chain has only the hash of the name.
ALTER TABLE keys ADD COLUMN key_hash text NOT NULL GENERATED ALWAYS AS
    ('sha256:' || encode(sha256(key::bytea), 'hex')) STORED;

CREATE INDEX keys_by_key_hash ON keys (key_hash, version);

-- The ends that the chain knows and this database does not, beside the list of single versions. They
-- stay, also when there is no such ring: the next restore can bring it.
CREATE TABLE ring_ends (
    key_hash    text    NOT NULL,
    certificate text    NOT NULL,  -- of the destruction that this database has lost
    reason      text    NOT NULL,
    until       integer NOT NULL,
    PRIMARY KEY (key_hash, certificate)
);

-- What the chain says about the versions that are here.
CREATE VIEW listed AS
    SELECT keys.key, keys.version, locked_at, destroyed_at, certificate, subject, reason,
        NULL::integer AS until, ends_ring
    FROM destruction_list JOIN keys USING (reference_hash)
    UNION ALL
    SELECT keys.key, keys.version, locked_at, destroyed_at, certificate, 'ring', reason,
        ring_ends.until, true
    FROM ring_ends JOIN keys ON keys.key_hash = ring_ends.key_hash
        AND keys.version <= ring_ends.until;
