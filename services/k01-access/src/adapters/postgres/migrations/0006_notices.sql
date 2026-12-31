-- What K01 says by itself (K01 LLD 5.1), and what is left of a message after its people (5.2).
ALTER TABLE message
  -- Only messages that somebody hands over belong to a run, have words and can come twice.
  ALTER COLUMN run DROP NOT NULL,
  ALTER COLUMN fingerprint DROP NOT NULL,
  ALTER COLUMN content_key DROP NOT NULL,
  ALTER COLUMN content_wrapped DROP NOT NULL,
  ALTER COLUMN content DROP NOT NULL,
  -- Of an incident, and of a request about the own data.
  ADD COLUMN severity text,
  ADD COLUMN outcome text,
  -- Somebody who has to know it could not be found.
  ADD COLUMN untold boolean NOT NULL DEFAULT false;
CREATE INDEX message_incident ON message (about) WHERE kind = 'incident' AND withdrawn IS NULL;

-- Who has left the organisation, for as long as a message for them can still come.
CREATE TABLE leaver (
  person text PRIMARY KEY,
  since timestamptz NOT NULL
);

-- Words for which nobody is left can name somebody who was erased.
UPDATE message SET content_key = NULL, content_wrapped = NULL, content = NULL, fingerprint = NULL,
  workflow = NULL, about = NULL
WHERE NOT EXISTS (SELECT FROM recipient WHERE recipient.message = message.id AND person IS NOT NULL);

-- As before, with severity and outcome. Only a text stays with those who have it when it is taken back.
DROP VIEW delivery;
CREATE VIEW delivery AS
SELECT known.*,
  NOT outdated AND due <= now()
    AND (state = 'queued' OR state = 'delivered' AND (kind = 'message' OR withdrawn IS NULL)) AS shown
FROM (
  SELECT recipient.message, recipient.place, recipient.person, recipient.due, recipient.delivered,
    recipient.seen, message.sender, message.kind, message.area, message.workflow, message.about,
    message.severity, message.outcome, message.content_key, message.content_wrapped, message.content,
    message.until, message.withdrawn, message.until <= now() - interval '30 days' AS outdated,
    CASE
      WHEN recipient.delivered IS NOT NULL THEN 'delivered'
      WHEN recipient.undeliverable THEN 'undeliverable'
      WHEN message.until <= least(now(), message.withdrawn) THEN 'expired'
      WHEN message.withdrawn IS NOT NULL THEN 'withdrawn'
      ELSE 'queued'
    END AS state
  FROM recipient JOIN message ON message.id = recipient.message
) AS known;
