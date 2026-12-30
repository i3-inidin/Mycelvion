-- The destructions of keys and how far each of them is (K18 LLD 4.8). A row is the certificate.
CREATE TABLE destructions (
    id               text        PRIMARY KEY,
    subject          text        NOT NULL,  -- the identifier of a ring, or one version of a key
    key              text        NOT NULL,
    versions         integer[]   NOT NULL,
    reason           text        NOT NULL,
    request          text        NOT NULL,  -- the process of the caller
    run              text        NOT NULL,
    requested        timestamptz NOT NULL,
    executed         timestamptz,
    backup_free_from timestamptz,
    signature        text,                  -- the SignatureSet of K18, as JSON
    evidence         text,                  -- the EvidenceRef of K13, as JSON
    UNIQUE (subject, request)
);

CREATE INDEX destructions_open ON destructions (requested) WHERE evidence IS NULL;

-- Finds the versions that nobody needs any more.
CREATE INDEX keys_replaced ON keys (purpose, replaced_at)
    WHERE replaced_at IS NOT NULL AND destroyed_at IS NULL;
