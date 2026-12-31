-- An entry is known by its hash. After a loss the evidence chain goes on in a new epoch, in which numbers
-- begin again (K13 LLD 6.1), so two versions can have the same one.
ALTER TABLE secret_version DROP CONSTRAINT secret_version_evidence_sequence_key;
ALTER TABLE secret_version ADD CONSTRAINT secret_version_evidence_hash_key UNIQUE (evidence_hash);
