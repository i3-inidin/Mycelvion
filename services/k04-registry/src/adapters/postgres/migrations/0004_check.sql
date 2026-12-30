-- Components ask all the time what is admitted under a name, also after its entry is retired (K04 LLD 3.1).
CREATE INDEX entry_name ON entry (kind, subject);

-- What ends when its last day is over.
CREATE INDEX admission_last_day ON admission (valid_until)
  WHERE state IN ('proposed', 'admitted', 'suspended', 'revalidation');
