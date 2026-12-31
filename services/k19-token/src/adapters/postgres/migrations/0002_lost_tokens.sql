-- Tokens that the ledger has lost and the evidence chain proves (K19 LLD 6). Their attempts stay taken.
-- What the chain does not say about them stays empty.
ALTER TABLE token
  ALTER COLUMN request DROP NOT NULL,
  ALTER COLUMN content DROP NOT NULL,
  ALTER COLUMN run DROP NOT NULL,
  ALTER COLUMN authorized DROP NOT NULL,
  ALTER COLUMN signed_in DROP NOT NULL,
  -- Only a token that cannot be used any more may lack anything.
  ADD CHECK (state <> 'reserved' OR num_nulls(request, content, run, authorized, signed_in) = 0);
