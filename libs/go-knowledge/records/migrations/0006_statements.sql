-- Statements (K09 LLD 2.2). Each is a derivative as well, with the same ID: its inputs are the revisions
-- that its sources belong to, and it is valid as long as the statement is in force.
CREATE TABLE statement (
  id uuid PRIMARY KEY REFERENCES derivative,
  area text NOT NULL,
  space text NOT NULL,
  status text NOT NULL
    CHECK (status IN ('proposal', 'proven', 'reviewed', 'authoritative', 'invalid', 'rejected')),
  -- Whether an agent or a model has written it.
  generated boolean NOT NULL,
  author text NOT NULL,
  owners text[] NOT NULL,
  -- The groups that may read it; NULL stands for the readers of the space.
  scope text[],
  language text NOT NULL,
  valid_from timestamptz,
  valid_until timestamptz,
  -- The passages that it rests on, with their objects and revisions.
  passages uuid[] NOT NULL,
  objects uuid[] NOT NULL,
  revisions integer[] NOT NULL,
  -- In the form of the contract (Relations).
  relations jsonb NOT NULL,
  -- The sealed text, and the hash of the text itself. The text is NULL once one of its sources was erased.
  text jsonb,
  text_hash text NOT NULL,
  -- What a second person has decided last; the justification is sealed and goes together with the text.
  reviewer text NOT NULL,
  reviewed timestamptz,
  justification jsonb,
  evidence text NOT NULL,
  created timestamptz NOT NULL,
  CONSTRAINT statement_space FOREIGN KEY (area, space) REFERENCES space (area, id)
);
CREATE INDEX statement_area ON statement (area, id);
