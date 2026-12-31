-- The versions that the evidence chain calls locked for good (K18 LLD 4.7 and 6.2). A database that was
-- put back does not know that they are, and a new key must not get such a number.
CREATE TABLE lock_list (
    reference_hash text PRIMARY KEY
);

-- Finds the locks that the chain does not have yet.
CREATE INDEX keys_locked ON keys (locked_at)
    WHERE locked_at IS NOT NULL AND destroyed_at IS NULL;

-- Up to when the locks of the chain were read; empty when nobody has read them. They have a time of
-- their own, because a program from before this step moves only the other one.
ALTER TABLE comparison ADD COLUMN locks timestamptz;
