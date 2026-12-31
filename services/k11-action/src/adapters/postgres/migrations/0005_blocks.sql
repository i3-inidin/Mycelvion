-- What guardians have said about action tokens (K11 LLD 4).

CREATE TABLE block (
  -- The declaration whose action token the guardian names. Its execution may not have begun.
  declaration uuid NOT NULL REFERENCES declaration ON DELETE CASCADE,
  -- The guardian that has spoken. Only the one that got the action counts, and only K11 knows which that is.
  guardian    text NOT NULL,
  reason      text NOT NULL,
  PRIMARY KEY (declaration, guardian)
);
CREATE INDEX declaration_token ON declaration ((record->>'token')) WHERE record->>'token' IS NOT NULL;
