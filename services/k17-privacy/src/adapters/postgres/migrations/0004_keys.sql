-- The keys of the person that K18 destroys for an erasure (K17 LLD 3.4). A row is an order to K18. A ring
-- has a second one when something could come under the pseudonym after the first.
CREATE TABLE data_request_key (
    request uuid NOT NULL REFERENCES data_request ON DELETE CASCADE,
    purpose text NOT NULL,
    -- 0 and empty except for the rings of the evidence chain.
    year integer NOT NULL,
    class text NOT NULL,
    -- The name of the order at K18: the ID of the request, or one of its own for a second order.
    process uuid NOT NULL,
    state text NOT NULL,
    -- When K18 has answered the last time.
    asked timestamptz,
    -- The certificate of K18, also as it was sent.
    certificate jsonb,
    PRIMARY KEY (request, purpose, year, class, process)
);

-- The entry that every key is destroyed.
ALTER TABLE data_request ADD COLUMN erased jsonb;
