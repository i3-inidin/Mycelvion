-- A step takes the messages of one kind, also while many of another kind wait.
CREATE INDEX outbox_kind ON outbox (kind, sequence);
