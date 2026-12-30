-- The index of the evidence chain (K13 LLD 1 and 3.1). The log is the truth: every row of entries
-- follows from an entry of the log, except for its idempotency key.

CREATE TABLE entries (
    epoch           integer     NOT NULL CHECK (epoch > 0),
    sequence        bigint      NOT NULL CHECK (sequence >= 0),
    leaf            bytea       NOT NULL CHECK (length(leaf) = 32),
    accepted        timestamptz NOT NULL,
    type            text        NOT NULL,
    source          text        NOT NULL,
    area            text,
    run             uuid        NOT NULL,
    principal       text,
    idempotency_key text,
    PRIMARY KEY (epoch, sequence),
    CONSTRAINT entries_key UNIQUE (source, idempotency_key)
);
CREATE INDEX entries_run ON entries (run);
CREATE INDEX entries_type ON entries (type, accepted);
CREATE INDEX entries_area ON entries (area, accepted) WHERE area IS NOT NULL;
CREATE INDEX entries_principal ON entries (principal, accepted) WHERE principal IS NOT NULL;
CREATE INDEX entries_accepted ON entries (accepted);

-- The content of the last round, so that a round that did not reach the log can be finished.
CREATE TABLE pending (
    epoch    integer NOT NULL,
    sequence bigint  NOT NULL,
    content  bytea   NOT NULL,
    PRIMARY KEY (epoch, sequence)
);

-- One row that is written to find out whether the database takes writes.
CREATE TABLE probe (
    single boolean     PRIMARY KEY DEFAULT true CHECK (single),
    tried  timestamptz NOT NULL
);
