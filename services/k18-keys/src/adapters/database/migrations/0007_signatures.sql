-- Finds the entry of a call by the hashes of what it gave, such as signatures (K18 LLD 4.7). An entry
-- is canonical JSON: a quotation mark within a value has a backslash before it, so this finds only
-- the member itself. The index has the entries from before, gets a new one together with its row, and
-- loses it with its row.
CREATE INDEX journal_outputs ON journal
    USING hash (substring(entry FROM '"outputs":\[([^]]*)\]'));
