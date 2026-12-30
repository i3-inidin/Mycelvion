-- Items of sources with their revisions, rights and deletions (K09 LLD 2.1 and 3.4), and the work that
-- waits for them (3.1).
CREATE TABLE object (
  id uuid PRIMARY KEY,
  source uuid NOT NULL REFERENCES source,
  area text NOT NULL,
  -- The ID of the item in its source. After a deletion only the hash of it is left.
  name text,
  name_hash text NOT NULL,
  container text NOT NULL,
  data_class text NOT NULL,
  external_author boolean,
  revision integer NOT NULL,
  rights integer NOT NULL,
  described text NOT NULL,
  confirmed timestamptz NOT NULL,
  evidence text NOT NULL,
  created timestamptz NOT NULL DEFAULT now(),
  -- The number of its deletion.
  deletion bigint,
  CHECK ((name IS NULL) = (deletion IS NOT NULL))
);
CREATE UNIQUE INDEX object_name ON object (source, name_hash) WHERE deletion IS NULL;
CREATE INDEX object_deleted ON object (source, name_hash) WHERE deletion IS NOT NULL;

CREATE TABLE revision (
  object uuid NOT NULL REFERENCES object,
  number integer NOT NULL,
  content_hash text NOT NULL,
  size integer NOT NULL,
  media_type text NOT NULL,
  language text NOT NULL,
  source_version text NOT NULL,
  modified timestamptz NOT NULL,
  -- Where the sealed original lies; empty once it is removed.
  place text NOT NULL,
  -- The wrapped data key and what it seals here; empty after a deletion.
  key text NOT NULL,
  wrapped bytea NOT NULL,
  description bytea NOT NULL,
  evidence text NOT NULL,
  created timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (object, number)
);

CREATE TABLE rights (
  object uuid NOT NULL REFERENCES object,
  version integer NOT NULL,
  groups text[] NOT NULL,
  persons text[] NOT NULL,
  owner text NOT NULL,
  stale boolean NOT NULL,
  evidence text NOT NULL,
  created timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (object, version)
);

-- Append only. After a restore it can name an object that the database does not have.
CREATE TABLE deletion (
  sequence bigint PRIMARY KEY,
  object uuid NOT NULL UNIQUE,
  reason text NOT NULL CHECK (reason IN ('source_deleted', 'erasure', 'retention', 'admin')),
  request uuid,
  evidence text NOT NULL,
  deleted timestamptz NOT NULL
);

CREATE TABLE job (
  kind text NOT NULL,
  object uuid NOT NULL REFERENCES object,
  revision integer NOT NULL,
  attempts integer NOT NULL DEFAULT 0,
  due timestamptz NOT NULL DEFAULT now(),
  -- The number of the attempt that works on it at the moment.
  ticket bigint,
  -- Why the last attempt failed. A job that is given up stays, so that an administrator sees it.
  failure text NOT NULL DEFAULT '',
  given_up boolean NOT NULL DEFAULT false,
  created timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (kind, object, revision)
);
CREATE INDEX job_due ON job (due) WHERE NOT given_up;
CREATE SEQUENCE job_ticket;
