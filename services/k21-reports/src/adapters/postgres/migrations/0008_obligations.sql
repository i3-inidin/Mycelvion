-- What people have to do until a day (K21 LLD 2.3). Who has to do it, and what it is about, says the
-- incident that it follows from.
CREATE TABLE obligation (
  id text COLLATE "C" PRIMARY KEY,
  kind text NOT NULL,
  reference text COLLATE "C" NOT NULL,
  incident text COLLATE "C" NOT NULL REFERENCES incident,
  state text NOT NULL,
  due timestamptz NOT NULL
);
CREATE UNIQUE INDEX obligation_open ON obligation (kind, reference) WHERE state = 'open';
CREATE INDEX obligation_by_day ON obligation (state, due, id);

CREATE INDEX incident_of_agent ON incident ((content ->> 'agent')) WHERE state <> 'closed';
