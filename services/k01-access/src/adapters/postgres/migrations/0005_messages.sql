-- What people are to be told (K01 LLD 5.1). The words are sealed with a key of K18.
CREATE TABLE message (
  id text PRIMARY KEY,
  -- The component that has handed it over, such as k07.
  sender text NOT NULL,
  kind text NOT NULL,
  -- Without an area it is about the person alone.
  area text,
  workflow text,
  run text NOT NULL,
  -- The task, the incident or the data request that it is about.
  about text,
  -- A hash of everything that the sender has said, to tell a repeat from another message.
  fingerprint text NOT NULL,
  content_key text NOT NULL,
  content_wrapped bytea NOT NULL,
  content bytea NOT NULL,
  -- When the next message of the run can begin. Only a message with a rate has it.
  run_goes_on timestamptz,
  until timestamptz NOT NULL,
  withdrawn timestamptz
);
CREATE INDEX message_run ON message (run) WHERE run_goes_on IS NOT NULL;
CREATE INDEX message_until ON message (until);

CREATE TABLE recipient (
  message text NOT NULL REFERENCES message (id) ON DELETE CASCADE,
  place integer NOT NULL,
  -- Empty after the person has been erased.
  person text,
  -- From then on the person can have it.
  due timestamptz NOT NULL,
  delivered timestamptz,
  seen timestamptz,
  undeliverable boolean NOT NULL DEFAULT false,
  PRIMARY KEY (message, place)
);
CREATE INDEX recipient_person ON recipient (person, due, message);

-- Every message at each of its recipients: in which state it is, whether nobody needs it any more, and
-- whether the person finds it. A notice about a task that was taken back is of no use to anybody.
CREATE VIEW delivery AS
SELECT known.*,
  NOT outdated AND due <= now()
    AND (state = 'queued' OR state = 'delivered' AND NOT (kind = 'task' AND withdrawn IS NOT NULL)) AS shown
FROM (
  SELECT recipient.message, recipient.place, recipient.person, recipient.due, recipient.delivered,
    recipient.seen, message.sender, message.kind, message.area, message.workflow, message.about,
    message.content_key, message.content_wrapped, message.content, message.until, message.withdrawn,
    message.until <= now() - interval '30 days' AS outdated,
    CASE
      WHEN recipient.delivered IS NOT NULL THEN 'delivered'
      WHEN recipient.undeliverable THEN 'undeliverable'
      WHEN message.until <= least(now(), message.withdrawn) THEN 'expired'
      WHEN message.withdrawn IS NOT NULL THEN 'withdrawn'
      ELSE 'queued'
    END AS state
  FROM recipient JOIN message ON message.id = recipient.message
) AS known;
