-- What connectors compare with their source (K09 LLD part 2), and the label of an item, from which its data
-- class follows at the moment of a question (LLD 3.1).
ALTER TABLE object ADD COLUMN label text NOT NULL DEFAULT '';
ALTER TABLE object DROP COLUMN data_class;

CREATE INDEX object_held ON object (source, id) WHERE deletion IS NULL;
