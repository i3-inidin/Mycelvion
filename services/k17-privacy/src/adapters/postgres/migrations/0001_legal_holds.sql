-- Legal holds (K17 LLD 3.1). People are named by their pseudonym, because holders ask with it. What
-- somebody has written is sealed with k17.data and can only be read through K18.
CREATE TABLE legal_hold (
    id uuid PRIMARY KEY,
    area text NOT NULL,
    state text NOT NULL CHECK (state IN ('proposed', 'active', 'release_proposed', 'released', 'rejected')),
    case_reference jsonb NOT NULL,
    holders text[] NOT NULL,
    -- When a second person confirmed the hold.
    since timestamptz,
    review_due timestamptz NOT NULL,
    -- The review that has been announced. A new review date is announced again.
    review_told timestamptz,
    created timestamptz NOT NULL
);

CREATE INDEX legal_hold_area ON legal_hold (area, created);

CREATE TABLE legal_hold_person (
    hold uuid NOT NULL REFERENCES legal_hold ON DELETE CASCADE,
    person text NOT NULL,
    PRIMARY KEY (hold, person)
);

CREATE INDEX legal_hold_person_person ON legal_hold_person (person);

-- Every change with its person. The first one proposes the hold.
CREATE TABLE legal_hold_step (
    hold uuid NOT NULL REFERENCES legal_hold ON DELETE CASCADE,
    number integer NOT NULL,
    change text NOT NULL,
    person text NOT NULL,
    at timestamptz NOT NULL,
    justification jsonb,
    PRIMARY KEY (hold, number)
);
