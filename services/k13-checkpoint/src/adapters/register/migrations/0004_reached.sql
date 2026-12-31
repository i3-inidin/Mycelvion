-- How many entries an epoch had is what the next one says: at least those of the last tree that was signed, and
-- more when the acceptor still knew of them (K13 LLD 6.1).
ALTER TABLE closed RENAME COLUMN signed TO reached;
