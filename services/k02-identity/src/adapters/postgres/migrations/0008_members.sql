-- Who belongs to a group (K02 LLD 3.6).
CREATE INDEX membership_group ON membership (group_id, person);
