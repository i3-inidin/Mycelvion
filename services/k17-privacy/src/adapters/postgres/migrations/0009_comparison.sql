-- The comparison of this database with the entries of K17 in the evidence chain (K17 LLD 3.6), in one row. The time is
-- when the last one began. It comes back with a backup, and that shows that something can be missing.
CREATE TABLE chain_comparison (
    single boolean PRIMARY KEY DEFAULT true CHECK (single),
    until timestamptz
);

INSERT INTO chain_comparison DEFAULT VALUES;

-- The requests and legal holds that the evidence chain has and this database lacks. Whose they are nobody knows here.
CREATE TABLE loss (
    id uuid PRIMARY KEY,
    -- That of the request, or legal_hold.
    kind text NOT NULL,
    area text NOT NULL,
    at timestamptz NOT NULL
);

-- A refusal that is known only from the evidence chain has no words.
ALTER TABLE data_request_decision ALTER COLUMN justification DROP NOT NULL;
