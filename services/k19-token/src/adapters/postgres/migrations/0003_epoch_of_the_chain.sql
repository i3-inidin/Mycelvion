-- The epoch of the evidence chain in which that of the ledger has begun (K19 LLD 6). When the chain is in another
-- one, it has lost entries, and nobody knows what the ledger has lost with them.
ALTER TABLE ledger ADD COLUMN chain bigint NOT NULL DEFAULT 1;
