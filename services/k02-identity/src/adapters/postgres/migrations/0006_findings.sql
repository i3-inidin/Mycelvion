-- Findings that a person has to look at (K02 LLD 7.2).

-- Whether the other components have heard that the group is missing; they hear it once.
ALTER TABLE missing_group ADD COLUMN told boolean NOT NULL DEFAULT false;
