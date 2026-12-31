-- What K09 makes of originals: passages in the indexes, and the inputs of every derivative (K09 LLD 2.1).
-- The indexes of an area can be built anew beside those in use; a generation is one of these sets.
CREATE TABLE generation (
  area text NOT NULL,
  number integer NOT NULL,
  state text NOT NULL CHECK (state IN ('building', 'active', 'retired')),
  created timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (area, number)
);
CREATE UNIQUE INDEX generation_active ON generation (area) WHERE state = 'active';

CREATE TABLE derivative (
  id uuid PRIMARY KEY,
  kind text NOT NULL CHECK (kind IN ('fulltext', 'vector', 'statement', 'glossary')),
  area text NOT NULL,
  generation integer NOT NULL,
  generator text NOT NULL,
  -- Whether everything of the inputs could be read.
  complete boolean NOT NULL,
  -- False once one of the inputs is deleted.
  valid boolean NOT NULL DEFAULT true,
  evidence text NOT NULL,
  created timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE derivative_input (
  derivative uuid NOT NULL REFERENCES derivative ON DELETE CASCADE,
  object uuid NOT NULL REFERENCES object,
  revision integer NOT NULL,
  PRIMARY KEY (derivative, object, revision)
);
CREATE INDEX derivative_input_object ON derivative_input (object);

CREATE TABLE passage (
  id uuid NOT NULL,
  generation integer NOT NULL,
  object uuid NOT NULL REFERENCES object,
  revision integer NOT NULL,
  position integer NOT NULL,
  starts integer NOT NULL,
  ends integer NOT NULL,
  -- 0 when the format has no pages.
  page integer NOT NULL,
  language text NOT NULL,
  -- The hash of its text and path, which only the indexes hold.
  hash text NOT NULL,
  -- current: searches find it. replaced: others took its place, and the indexes do not know it yet.
  -- retired: no search finds it any more, but a citation still leads to it.
  state text NOT NULL CHECK (state IN ('current', 'replaced', 'retired')),
  PRIMARY KEY (id, generation)
);
CREATE INDEX passage_object ON passage (object, generation) WHERE state <> 'retired';
