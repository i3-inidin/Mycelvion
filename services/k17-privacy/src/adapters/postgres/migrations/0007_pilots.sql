-- The pilot mode of an area (K17 LLD 5). An area without a row has none.
CREATE TABLE pilot (
    area text PRIMARY KEY,
    groups text[] NOT NULL CHECK (cardinality(groups) > 0),
    starts timestamptz NOT NULL,
    ends timestamptz NOT NULL CHECK (ends > starts)
);
