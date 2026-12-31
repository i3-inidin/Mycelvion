-- What the chain has found wrong in the log or in its index and has to look at again, also after a
-- restart (K13 LLD 3.3). At most one row for each epoch.

CREATE TABLE suspect (
    epoch         integer PRIMARY KEY CHECK (epoch > 0),
    kind          text    NOT NULL,
    first_number  bigint  NOT NULL CHECK (first_number >= 0),
    second_number bigint  NOT NULL CHECK (second_number >= 0)
);
