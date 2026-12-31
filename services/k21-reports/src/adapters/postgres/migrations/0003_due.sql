-- Work that K21 has to do at some time without a signal, such as asking again who answers for an incident
-- (K21 LLD 2, step 4). A row is gone as soon as nothing is left to do.
CREATE TABLE due (
  duty text NOT NULL,
  -- What it is about, for the duty owners an incident.
  about text COLLATE "C" NOT NULL,
  attempts integer NOT NULL DEFAULT 0,
  at timestamptz NOT NULL,
  PRIMARY KEY (duty, about)
);
CREATE INDEX due_next ON due (duty, at);
