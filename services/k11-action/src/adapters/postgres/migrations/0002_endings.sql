-- What is over is found by its age (K11 LLD 3.5 and 6.2).

CREATE INDEX attempt_ended ON attempt (expires) WHERE ending IS NOT NULL;
CREATE INDEX referral_expires ON referral (expires);
CREATE INDEX declaration_created ON declaration (created);
