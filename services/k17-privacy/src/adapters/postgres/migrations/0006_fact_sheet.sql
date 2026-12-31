-- The fact sheet of the installation (K17 LLD 4.2), in one row. The content is what the hash is about.
CREATE TABLE fact_sheet (
    single boolean PRIMARY KEY DEFAULT true CHECK (single),
    content jsonb NOT NULL,
    hash text NOT NULL,
    changed timestamptz NOT NULL,
    checked timestamptz NOT NULL
);
