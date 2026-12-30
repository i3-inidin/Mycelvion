-- A legal hold can keep the records of a person, so old records are found by person (K16 LLD 4.3).
DROP INDEX usage_principal;
CREATE INDEX usage_principal ON usage (principal, at);
-- The reservation of a call that still runs when its person is erased stays without its run.
ALTER TABLE reservation ALTER COLUMN run DROP NOT NULL;
