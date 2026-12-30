-- What was signed (K13 LLD 1.1 and 4.1). It is kept apart from the log, so that nobody who can change the
-- log can also change what the next tree is compared with. Rows are only added.

-- The public keys that signed. K18 publishes them too, but the notes have to outlive every key store
-- (K18 LLD 4.7).
CREATE TABLE keys (
    thumbprint text PRIMARY KEY,
    jwk        text NOT NULL
);

CREATE TABLE checkpoints (
    epoch        bigint      NOT NULL CHECK (epoch > 0),
    size         bigint      NOT NULL CHECK (size > 0),
    root         bytea       NOT NULL CHECK (length(root) = 32),
    note         bytea       NOT NULL,
    created      timestamptz NOT NULL,
    classical    text        NOT NULL REFERENCES keys (thumbprint),
    post_quantum text        NOT NULL REFERENCES keys (thumbprint),
    PRIMARY KEY (epoch, size)
);
