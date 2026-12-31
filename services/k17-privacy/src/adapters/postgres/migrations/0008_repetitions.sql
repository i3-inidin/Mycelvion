-- What a holder last said about an erasure whose data had come back with a backup, and the entry about it
-- (K17 LLD 3.6).
ALTER TABLE data_request_part ADD COLUMN repetition jsonb;
-- Holders ask what they have confirmed since a time.
CREATE INDEX data_request_part_confirmed ON data_request_part (component, confirmed);
