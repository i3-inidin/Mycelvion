-- After a restore the database can have what was erased since the backup (K17 LLD 3.6). This is the time until which
-- it has every erasure that K17 has named to the component. The first comparison writes the row.
CREATE TABLE privacy_complete (
  single boolean PRIMARY KEY DEFAULT true CHECK (single),
  until timestamptz NOT NULL
);
-- repeating: the component has to carry out an erasure again; repeated: K17 has to learn that. An instance of the
-- version before does not know the two states and leaves such a request alone during an update.
ALTER TABLE privacy_request DROP CONSTRAINT privacy_request_state_check;
ALTER TABLE privacy_request ADD CONSTRAINT privacy_request_state_check
  CHECK (state IN ('waiting', 'held', 'answered', 'confirmed', 'repeating', 'repeated'));
-- Since when the component knows that it has to carry out this erasure again; NULL for all others.
ALTER TABLE privacy_request ADD COLUMN repeats timestamptz;
-- Whether the first look of a repetition is over: everything was erased, or a legal hold keeps it. What comes after
-- that, such as a second look, keeps no unit closed.
ALTER TABLE privacy_request ADD COLUMN looked boolean NOT NULL DEFAULT false;
DROP INDEX privacy_request_next;
CREATE INDEX privacy_request_next ON privacy_request (next)
  WHERE state IN ('waiting', 'answered', 'repeating', 'repeated');
