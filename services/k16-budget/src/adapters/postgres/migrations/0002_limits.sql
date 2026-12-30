-- How much may happen in a period (K16 LLD 2 and 3.2). A limit counts in the table counter as budgets
-- do, but things or cents instead of millionths of a euro.
CREATE TABLE action_limit (
  id uuid PRIMARY KEY,
  area text NOT NULL,
  name text NOT NULL,
  unit text NOT NULL CHECK (unit IN ('count', 'amount_cents')),
  maximum bigint NOT NULL CHECK (maximum >= 0),
  period text NOT NULL CHECK (period IN ('hour', 'day', 'week', 'month')),
  key text[] NOT NULL,
  CONSTRAINT action_limit_once UNIQUE (area, name)
);
