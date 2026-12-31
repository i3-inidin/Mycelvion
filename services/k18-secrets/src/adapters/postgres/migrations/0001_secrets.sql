-- The credentials that components hold for systems outside (K18 LLD part 3, 2).

-- One value of a secret. Rows are never deleted, because evidence refers to them; only the value goes.
CREATE TABLE secret_version (
    -- Workload name of the holder.
    owner                   text        NOT NULL,
    name                    text        NOT NULL,
    version                 integer     NOT NULL CHECK (version > 0),
    kind                    text        NOT NULL,
    state                   text        NOT NULL CHECK (state IN ('current', 'overlap', 'destroyed')),
    -- The value, sealed with k18.secret for this owner, name and version.
    sealed                  jsonb,
    created                 timestamptz NOT NULL,
    -- Pseudonym of the person who has stored it, and why: the reason sealed as well, with its hash as the
    -- evidence chain has it.
    created_by              text        NOT NULL,
    reason_hash             text        NOT NULL,
    reason                  jsonb       NOT NULL,
    -- End of the overlap, once another version has taken its place.
    readable_until          timestamptz,
    expires                 timestamptz,
    last_read               timestamptz,
    -- Place of the entry in the evidence chain that proves the creation.
    evidence_sequence       bigint      NOT NULL UNIQUE,
    evidence_hash           text        NOT NULL,
    -- Who has destroyed it and why. Nobody has when the overlap has ended, and only the hash of the reason
    -- is there when K18 knows the destruction from the evidence chain alone.
    destroyed               timestamptz,
    destroyed_by            text,
    destruction_reason_hash text,
    destruction_reason      jsonb,
    PRIMARY KEY (owner, name, version),
    CHECK ((state = 'destroyed') = (sealed IS NULL)),
    CHECK ((state = 'destroyed') = (destroyed IS NOT NULL)),
    CHECK (state <> 'overlap' OR readable_until IS NOT NULL)
);
CREATE UNIQUE INDEX secret_version_current ON secret_version (owner, name) WHERE state = 'current';
CREATE INDEX secret_version_overlap ON secret_version (readable_until) WHERE state = 'overlap';

-- How far the comparison with the evidence chain has come.
CREATE TABLE comparison (
    only_row boolean     PRIMARY KEY DEFAULT true CHECK (only_row),
    -- Time of the newest entry that K18 has looked at.
    compared timestamptz NOT NULL DEFAULT 'epoch'
);
INSERT INTO comparison DEFAULT VALUES;
