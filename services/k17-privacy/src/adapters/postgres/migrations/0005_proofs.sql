-- The end of a data request (K17 LLD 3.4). The entries of K17 about it in the evidence chain, in their
-- order: the proof package has to prove each of them.
ALTER TABLE data_request ADD COLUMN entries jsonb NOT NULL DEFAULT '[]';

-- The proof package of a complete request, as K17 has signed it. It has no words of anybody and names only
-- the person concerned, by their pseudonym.
CREATE TABLE data_request_proof (
    request uuid PRIMARY KEY REFERENCES data_request ON DELETE CASCADE,
    archive bytea NOT NULL
);
