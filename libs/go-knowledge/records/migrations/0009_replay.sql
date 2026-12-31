-- Since when the deletions are compared with the evidence chain as long as that is not finished (K09 LLD
-- 3.4). Each deletion that is brought back moves the last number without a gap, so a comparison that breaks
-- off would begin too late the next time. NULL when nothing is under way.
CREATE TABLE deletion_replay (
  only_row boolean PRIMARY KEY DEFAULT true CHECK (only_row),
  since    timestamptz
);
INSERT INTO deletion_replay DEFAULT VALUES;
