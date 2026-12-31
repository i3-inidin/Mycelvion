-- The key with which recipients are hidden, as K18 has wrapped it. There is one row at the most.
CREATE TABLE index_key (
    single boolean PRIMARY KEY DEFAULT true CHECK (single),
    key text NOT NULL,
    wrapped bytea NOT NULL,
    name text NOT NULL GENERATED ALWAYS AS ('sha256:' || encode(sha256(wrapped), 'hex')) STORED
);

-- What has gone to whom, as long as it can count. What is hidden is an agent together with a domain
-- or an address; it is an index that shows neither. Indexes of different keys cannot be compared,
-- so the name of the key stands beside each one.
CREATE TABLE sends (
    hidden bytea NOT NULL,
    jti text NOT NULL,
    key_name text NOT NULL,
    sent timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY (hidden, jti)
);

CREATE INDEX sends_key_name ON sends (key_name);
CREATE INDEX sends_sent ON sends (sent);

-- Marks a token as used and counts its request for everybody whom it reaches: "new". Otherwise it
-- changes nothing and says why: "unknown", "used", "other_key" when somebody has replaced the key
-- or taken it away, or the kind of the limit that is reached.
CREATE FUNCTION use_token(
    token text, issued timestamptz, ends timestamptz,
    with_key text, indexes bytea[], kinds text[], limits bigint[], counting interval
) RETURNS text LANGUAGE plpgsql AS $$
DECLARE
    full_kind text;
BEGIN
    IF cardinality(indexes) > 0 THEN
        -- Requests with recipients wait for each other here, so that each one sees what those
        -- before it have counted. The row is changed and not only locked: where a transaction
        -- keeps to an older state, only a change ends with an error.
        UPDATE beginning SET began = began;
    END IF;
    PERFORM 1 FROM beginning WHERE began <= issued;
    IF NOT FOUND THEN
        RETURN 'unknown';
    END IF;
    PERFORM 1 FROM used_tokens WHERE jti = token;
    IF FOUND THEN
        RETURN 'used';
    END IF;
    IF cardinality(indexes) > 0 AND (
        NOT EXISTS (SELECT FROM index_key WHERE name = with_key)
        OR (SELECT min(key_name) <> with_key OR max(key_name) <> with_key FROM sends)
    ) THEN
        RETURN 'other_key';
    END IF;
    SELECT wanted.kind INTO full_kind
        FROM unnest(indexes, kinds, limits) AS wanted (hidden, kind, most)
        WHERE (
            SELECT count(*) < wanted.most FROM sends
            WHERE sends.hidden = wanted.hidden AND sends.sent > clock_timestamp() - counting
        ) IS NOT TRUE
        ORDER BY wanted.kind LIMIT 1;
    IF FOUND THEN
        RETURN full_kind;
    END IF;
    INSERT INTO used_tokens (jti, expires) VALUES (token, ends) ON CONFLICT DO NOTHING;
    IF NOT FOUND THEN
        RETURN 'used';
    END IF;
    INSERT INTO sends (hidden, jti, key_name) SELECT unnest(indexes), token, with_key;
    RETURN 'new';
END
$$;
