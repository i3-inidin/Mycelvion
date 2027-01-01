-- How far a chain is gone, because it is old and K13 has it (K18 LLD 4.6). A chain ends after a day,
-- so all of it goes some day; its last section no longer has to stay for the next one.
CREATE TABLE removed (
    instance text   PRIMARY KEY,
    last     bigint NOT NULL CHECK (last > 0)
);

-- From now on an entry may go when it is 30 days old and the table above says that its section does.
CREATE OR REPLACE FUNCTION keep_entry() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' AND OLD.time < now() - interval '720 hours' AND EXISTS (
        SELECT FROM removed WHERE removed.instance = OLD.instance AND removed.last >= OLD.sequence
    ) THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'the journal only grows';
END
$$;

-- Up to when the sections of the chain were read, as for the locks: a program from before this step
-- does not know that the chain can have more of the journal than this database.
ALTER TABLE comparison ADD COLUMN sections timestamptz;
