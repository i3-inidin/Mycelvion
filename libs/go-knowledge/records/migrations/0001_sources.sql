-- Knowledge spaces and sources of the knowledge layer (K09 LLD 2). Both units of K09 use this database.
CREATE TABLE space (
  area text NOT NULL,
  id text NOT NULL,
  name text NOT NULL,
  data_class text NOT NULL,
  writers text[] NOT NULL,
  readers text[] NOT NULL,
  evidence text NOT NULL,
  changed timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (area, id)
);

CREATE TABLE source (
  id uuid PRIMARY KEY,
  area text NOT NULL,
  name text NOT NULL,
  standard text NOT NULL,
  connector text NOT NULL,
  idm text NOT NULL,
  rights_mode text NOT NULL CHECK (rights_mode IN ('taken_over', 'mapped', 'live_only', 'row_owner')),
  config_ref text NOT NULL,
  -- What an administrator can change later, in the form of the contract (SourceSettings).
  settings jsonb NOT NULL,
  space text GENERATED ALWAYS AS (settings ->> 'space') STORED,
  mapping_version integer NOT NULL,
  stopped boolean NOT NULL,
  -- The entry of the evidence chain about the last change.
  evidence text NOT NULL,
  created timestamptz NOT NULL DEFAULT now(),
  changed timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT source_name UNIQUE (area, name),
  CONSTRAINT source_connector UNIQUE (connector),
  CONSTRAINT source_space FOREIGN KEY (area, space) REFERENCES space (area, id)
);

-- What the connector of a source reported last, in the form of the contract (SyncState).
CREATE TABLE sync (
  source uuid PRIMARY KEY REFERENCES source,
  report jsonb NOT NULL,
  reported timestamptz NOT NULL
);
