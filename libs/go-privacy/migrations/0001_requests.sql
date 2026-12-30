-- Requests of people that K17 has sent to this component (K17 LLD 3.2).
CREATE TABLE privacy_request (
  request uuid PRIMARY KEY,
  kind text NOT NULL,
  subject text NOT NULL,
  due timestamptz NOT NULL,
  -- waiting: the component has to act; held: a legal hold keeps the data; answered: K17 has to learn
  -- the result; confirmed: K17 has it.
  state text NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'held', 'answered', 'confirmed')),
  -- How often K17 has asked. A state that was reached before the last time does not count.
  asked integer NOT NULL DEFAULT 1,
  -- When the component goes on with a request that is waiting or answered.
  next timestamptz NOT NULL DEFAULT now(),
  -- Whether the component has taken a step already, and what all steps so far have to confirm.
  begun boolean NOT NULL DEFAULT false,
  confirmation jsonb NOT NULL DEFAULT '{}',
  -- Since when the component has tried in vain.
  failed timestamptz,
  -- When K17 said that the whole request is complete.
  ended timestamptz
);
CREATE INDEX privacy_request_next ON privacy_request (next) WHERE state IN ('waiting', 'answered');
