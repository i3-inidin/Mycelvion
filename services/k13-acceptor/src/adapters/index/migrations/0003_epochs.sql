-- An idempotency key belongs to the entries of one epoch (K13 LLD 3.1 and 6.1). The rows of entries that a
-- restore has lost stay as they are, and their keys are free for the epoch after it.
-- The table suspect has at most one row from now on, which names the epoch it is about.

ALTER TABLE entries DROP CONSTRAINT entries_key;
ALTER TABLE entries ADD CONSTRAINT entries_key UNIQUE (source, idempotency_key, epoch);
