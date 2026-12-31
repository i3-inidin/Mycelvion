-- When a holder last had to carry out its part of an erasure again, because its database came back from a backup,
-- and the entry about it (K17 LLD 3.6).
ALTER TABLE data_request_part ADD COLUMN repeated timestamptz;
ALTER TABLE data_request_part ADD COLUMN repeated_evidence jsonb;
-- Holders ask what they have confirmed since a time.
CREATE INDEX data_request_part_confirmed ON data_request_part (component, confirmed);
