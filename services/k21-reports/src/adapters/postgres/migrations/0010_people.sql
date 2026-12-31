-- Who answers for incidents, and for obligations that follow from none, for requests of these people about
-- their own data (K21 LLD 2.5).
CREATE INDEX incident_of_owner ON incident USING gin ((content -> 'owners') jsonb_path_ops);
CREATE INDEX obligation_of_owner ON obligation USING gin ((content -> 'owners') jsonb_path_ops)
  WHERE incident IS NULL;
