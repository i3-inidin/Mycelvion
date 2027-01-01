-- Until when an attempt at the work can still write to an index, also one that has failed or was stopped: the index
-- can carry out a request that nobody waits for any more (K09 LLD 3.4).
ALTER TABLE job ADD COLUMN writes_until timestamptz;
UPDATE job SET writes_until = due WHERE ticket IS NOT NULL;
-- Work that was ordered again while somebody works on it. It begins anew when that attempt has ended.
ALTER TABLE job ADD COLUMN again boolean NOT NULL DEFAULT false;
