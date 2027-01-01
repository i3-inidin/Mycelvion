-- The comparison of this database with the entries of K17 in the evidence chain (K17 LLD 3.6), in one row. The time is
-- when the last one began. It comes back with a backup, and that shows that something can be missing.
CREATE TABLE chain_comparison (
    single boolean PRIMARY KEY DEFAULT true CHECK (single),
    until timestamptz
);

INSERT INTO chain_comparison DEFAULT VALUES;

-- The requests and legal holds that the evidence chain has and this database lacks. Whose they are nobody knows here.
-- Those that people have dealt with stay, because the evidence chain still has them. After a restore everything that is
-- missing is found anew, with a new time.
CREATE TABLE loss (
    id uuid PRIMARY KEY,
    -- That of the request, legal_hold, or proposed_hold.
    kind text NOT NULL,
    area text NOT NULL,
    -- When K17 has found it.
    found timestamptz NOT NULL,
    handled boolean NOT NULL DEFAULT false
);

-- A refusal that is known only from the evidence chain has no words.
ALTER TABLE data_request_decision ALTER COLUMN justification DROP NOT NULL;
