-- The connection to the IDM that the sign-in of a session named (K01 LLD part 4, 2).
--
-- It is empty if the sign-in named none. It is also empty for a session that the version before this one has
-- begun, which works beside it on the same database (K18 LLD 6.1) and does not know the column.
ALTER TABLE session ADD COLUMN connection text NOT NULL DEFAULT '';
