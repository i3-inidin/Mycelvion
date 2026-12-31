-- Who made a change and why (K18 LLD part 2, 3). Both are missing for what a release has brought and for
-- what K18 knows only from the evidence chain.
ALTER TABLE switch_change
    -- Pseudonym of the person.
    ADD COLUMN changed_by  text,
    -- Hash of the reason, as the evidence chain has it.
    ADD COLUMN reason_hash text,
    -- The reason, sealed with k18.data.
    ADD COLUMN reason      jsonb;
