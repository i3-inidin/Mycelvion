-- Activations that people have prepared (K18 LLD part 2, 3 and 4.3). A row stays when the activation has
-- ended: the hash of its warning in the evidence chain leads to the text that somebody was shown.
CREATE TABLE challenge (
    id            text        PRIMARY KEY,
    feature       text        NOT NULL,
    areas         text[]      NOT NULL CHECK (cardinality(areas) > 0),
    phrase        text        NOT NULL,
    warning_hash  text        NOT NULL,
    -- The warning, sealed with k18.data because it quotes reasons that people have written.
    warning       jsonb       NOT NULL,
    prepared_by   text        NOT NULL,
    second_person boolean     NOT NULL,
    state         text        NOT NULL CHECK (state IN ('open', 'waiting_second', 'confirmed', 'refused')),
    expires       timestamptz NOT NULL,
    refusals      integer     NOT NULL DEFAULT 0,
    -- What the first person has confirmed; the reason is sealed as well.
    reason_hash   text,
    reason        jsonb,
    jurisdictions text[]
);
CREATE INDEX challenge_waiting ON challenge (feature) WHERE state = 'waiting_second';

-- The second person who has confirmed an activation, if one was needed.
ALTER TABLE switch_change ADD COLUMN confirmed_by text;
