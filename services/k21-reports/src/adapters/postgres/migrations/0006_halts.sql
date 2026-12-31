-- The consequence that a halt of K14 follows from, for what K14 tells about it.
CREATE INDEX consequence_of_halt ON consequence ((content ->> 'halt')) WHERE content ->> 'halt' IS NOT NULL;
