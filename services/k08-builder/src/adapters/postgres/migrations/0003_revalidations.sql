-- Tests of admitted agents after incidents (K08 LLD 6 and 7).
CREATE TABLE revalidation (
  id text COLLATE "C" PRIMARY KEY,
  -- The admission in K04 that is blocked.
  admission text NOT NULL,
  entry text NOT NULL,
  version text NOT NULL,
  incident text NOT NULL,
  begun timestamptz NOT NULL,
  -- The last run, empty before the first one. The state follows from it, unless K04 does not wait any more.
  test_run text NOT NULL DEFAULT '',
  ended boolean NOT NULL DEFAULT false,
  -- K04 can say the same twice. An incident leads to one revalidation of an admission.
  UNIQUE (admission, incident)
);

CREATE INDEX revalidation_entry ON revalidation (entry, id);

-- The cases that people have made of incidents. They stay with the entry, for every later test of the agent.
CREATE TABLE incident_case (
  entry text NOT NULL,
  -- The ID of the case, which exists once in all test sets of the agent.
  id text COLLATE "C" NOT NULL,
  incident text NOT NULL,
  -- The case as JSON.
  content text NOT NULL,
  confirmed timestamptz NOT NULL,
  PRIMARY KEY (entry, id)
);
