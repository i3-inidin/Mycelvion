-- An entry is known by its hash. After a loss the evidence chain goes on in a new epoch, in which numbers
-- begin again (K13 LLD 6.1), so two changes can have the same one.
ALTER TABLE switch_change DROP CONSTRAINT switch_change_evidence_sequence_key;
ALTER TABLE switch_change ADD CONSTRAINT switch_change_evidence_hash_key UNIQUE (evidence_hash);
