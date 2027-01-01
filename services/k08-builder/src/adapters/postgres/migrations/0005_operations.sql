-- What an agent has read with a tool in a test (K08 LLD 4.2). Calls from before have none.
ALTER TABLE call ADD COLUMN operation text NOT NULL DEFAULT '';
