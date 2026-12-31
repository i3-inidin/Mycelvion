-- K17 can ask for the same erasure more than once (K17 LLD 3.3). The number of the asking on which the
-- component acts; it acts again only when a higher one comes.
ALTER TABLE privacy_request ADD COLUMN round integer NOT NULL DEFAULT 1;
