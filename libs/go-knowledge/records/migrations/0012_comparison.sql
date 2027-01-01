-- When the indexes of a generation are to be compared with the metadata again (K09 LLD 3.4). Those that are there
-- already are due at once, because something can have stayed in them before this release.
ALTER TABLE generation ADD COLUMN compare_due timestamptz NOT NULL DEFAULT now();
ALTER TABLE generation ALTER COLUMN compare_due SET DEFAULT now() + interval '1 day';
