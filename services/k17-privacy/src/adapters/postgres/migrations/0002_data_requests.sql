-- Data requests (K17 LLD 3). People are named by their pseudonym. The note of the person is sealed with
-- k17.data and goes when the request ends.
CREATE TABLE data_request (
    id uuid PRIMARY KEY,
    kind text NOT NULL CHECK (kind IN ('access', 'erasure', 'rectification', 'objection')),
    subject text NOT NULL,
    -- The subject, or the data protection officer who has opened it for them.
    opener text NOT NULL,
    area text NOT NULL,
    note jsonb,
    opened timestamptz NOT NULL,
    due timestamptz NOT NULL,
    -- Places in the evidence chain: the opening, set in the same transaction, and the last new round.
    evidence jsonb,
    resumed jsonb,
    -- The event of the opening is out.
    told boolean NOT NULL DEFAULT false,
    -- When holders were missing for too long.
    delayed timestamptz,
    ended timestamptz,
    rejected boolean NOT NULL DEFAULT false
);

-- A person has one open request of each kind at most.
CREATE UNIQUE INDEX data_request_open ON data_request (subject, kind) WHERE ended IS NULL;
CREATE INDEX data_request_subject ON data_request (subject, id);
CREATE INDEX data_request_area ON data_request (area, id);

-- The part of every holder that was in the registry when the request was opened.
CREATE TABLE data_request_part (
    request uuid NOT NULL REFERENCES data_request ON DELETE CASCADE,
    component text NOT NULL,
    first boolean NOT NULL,
    state text NOT NULL,
    round integer NOT NULL,
    -- NULL while K17 has to wait before it asks.
    asked timestamptz,
    -- What the holder has confirmed last, also if it does not count any more.
    confirmation jsonb,
    confirmed timestamptz,
    evidence jsonb,
    PRIMARY KEY (request, component)
);
