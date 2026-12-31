-- Keeps the event about a block for the event transport. A token that the block names is used up, so
-- that no later request with it reaches the tool, and nothing_sent says whether none has before. It
-- is false when the token was used up already, and when this database cannot know that: because it
-- is younger than the token, or because the token ended long ago. It is forgotten after an hour, so
-- half an hour leaves no doubt. The token of another tool is left alone and says nothing, because
-- the guardian of that tool has a database of its own.
CREATE FUNCTION keep_block(
    event text, occurred timestamptz, about text,
    token text, is_ours boolean, issued timestamptz, ends timestamptz
) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    IF token IS NOT NULL THEN
        INSERT INTO used_tokens (jti, expires)
            SELECT token, ends FROM beginning
            WHERE is_ours AND began <= issued AND ends >= now() - interval '30 minutes'
            ON CONFLICT DO NOTHING;
        about := about::jsonb || jsonb_build_object('nothing_sent', FOUND);
    END IF;
    -- The same event comes again when the answer to the first statement was lost. If the first one
    -- has been sent by then, the second one says false. The transport drops it by its identifier.
    INSERT INTO outbox (id, name, time, data) VALUES (event, 'k20.blocked', occurred, about)
        ON CONFLICT (id) DO NOTHING;
END
$$;
