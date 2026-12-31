-- The time until which every question has its end is never newer than the patience of a look (K05 LLD 2.6). A newer
-- one means that a clock has gone back, but that of a new database (step 5) is newer, so it goes back an hour.
UPDATE settled SET known = known - interval '1 hour';
