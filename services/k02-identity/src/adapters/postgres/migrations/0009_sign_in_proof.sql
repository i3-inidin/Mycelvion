-- What the IDM has said about the sign-in behind a session: only its hash, and how the person signed in. A
-- session from before this step has none, and proves no fresh sign-in.
ALTER TABLE session ADD COLUMN assertion_hash text, ADD COLUMN class text NOT NULL DEFAULT '',
  ADD COLUMN methods text[] NOT NULL DEFAULT '{}';
