-- What the controller has decided about a data request (K17 LLD 3.3). The justification is sealed with
-- k17.data. Who has decided is in the evidence chain.
CREATE TABLE data_request_decision (
    request uuid NOT NULL REFERENCES data_request ON DELETE CASCADE,
    number integer NOT NULL,
    decision text NOT NULL CHECK (decision IN ('settle', 'reject')),
    holder text,
    justification jsonb NOT NULL,
    at timestamptz NOT NULL,
    PRIMARY KEY (request, number)
);
