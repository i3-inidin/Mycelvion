-- Events of the unit that the event transport does not have yet (ADR-0036). A row is written with the
-- change that it is about, and goes as soon as the transport has stored the event.
CREATE TABLE outbox (
    sequence bigint      GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    id       text        NOT NULL UNIQUE,
    name     text        NOT NULL,  -- as in the contract, e.g. k18.key.locked
    time     timestamptz NOT NULL,
    data     text        NOT NULL   -- as JSON
);
