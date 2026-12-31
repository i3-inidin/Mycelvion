-- The time since which this database knows every token that has reached the tool. There is one row.
CREATE TABLE beginning (
    single boolean PRIMARY KEY DEFAULT true CHECK (single),
    began timestamptz NOT NULL DEFAULT now()
);

INSERT INTO beginning DEFAULT VALUES;

-- The tokens that have reached the tool, until nobody can use them any more.
CREATE TABLE used_tokens (
    jti text PRIMARY KEY,
    expires timestamptz NOT NULL
);
