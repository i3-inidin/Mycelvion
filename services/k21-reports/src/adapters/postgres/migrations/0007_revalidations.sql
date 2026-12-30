-- The incidents that keep an agent from running, by its entry in the registry, for what K04 tells about it.
CREATE INDEX consequence_of_entry ON consequence ((content ->> 'entry')) WHERE content ->> 'entry' IS NOT NULL;
