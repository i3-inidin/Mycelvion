-- Work can be about a statement as well, or about an object that a restored database does not know (K09 LLD
-- 3.1 and 3.4).
ALTER TABLE job DROP CONSTRAINT job_object_fkey;
