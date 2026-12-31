-- Epochs that have ended, because a restore had lost entries (K13 LLD 6.1). What was signed about the lost ones
-- stays in the table of checkpoints. Rows are only added.
CREATE TABLE closed (
    epoch    bigint PRIMARY KEY,
    -- size of the tree that is left; its checkpoint has the root. It is empty if nothing came back
    restored bigint CHECK (restored > 0),
    -- size of the last tree that was signed
    signed   bigint NOT NULL CHECK (signed > coalesce(restored, 0)),
    FOREIGN KEY (epoch, restored) REFERENCES checkpoints (epoch, size)
);
