-- What belongs to a person, and what was erased for a request (K09 LLD 3.7).
CREATE INDEX rights_owner ON rights (owner);
CREATE INDEX deletion_request ON deletion (request) WHERE request IS NOT NULL;
