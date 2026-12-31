-- Test runs after incidents (K08 LLD 6). Both are empty for the run of a draft.
ALTER TABLE test_run ADD COLUMN revalidation text NOT NULL DEFAULT '';
ALTER TABLE test_run ADD COLUMN incident text NOT NULL DEFAULT '';
