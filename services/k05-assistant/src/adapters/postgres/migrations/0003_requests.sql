-- An erasure deletes conversations in one step, so none waits for the end of one any more. The requests of
-- people are in the table of libs/go-privacy.
ALTER TABLE conversation DROP COLUMN request;
