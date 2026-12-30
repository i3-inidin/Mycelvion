-- Time stamps over the notes of checkpoints (K13 LLD 4.2). One covers all checkpoints before it in its
-- epoch. Rows are only added.
CREATE TABLE stamps (
    epoch    bigint      NOT NULL,
    size     bigint      NOT NULL,
    provider text        NOT NULL,
    token    bytea       NOT NULL,
    -- by the clock of the provider
    stamped  timestamptz NOT NULL,
    -- by ours
    received timestamptz NOT NULL,
    PRIMARY KEY (epoch, size),
    FOREIGN KEY (epoch, size) REFERENCES checkpoints (epoch, size)
);

-- Periods in which checkpoints waited for a time stamp for too long. The evidence chain has an entry for
-- the beginning and one for the end; ended is empty as long as there is none.
CREATE TABLE gaps (
    began  timestamptz NOT NULL,
    reason text        NOT NULL,
    ended  timestamptz
);

-- One at a time.
CREATE UNIQUE INDEX gaps_open ON gaps ((ended IS NULL)) WHERE ended IS NULL;
