-- Why no kept answer may cite it any more (K05 LLD 3.4): it can also be a statement that was rejected or replaced,
-- or something that K09 does not know. Until now there were only deletions.
ALTER TABLE deleted ADD COLUMN reason text NOT NULL DEFAULT 'source_deleted'
  CHECK (reason IN ('source_deleted', 'statement_ended', 'source_unknown'));
