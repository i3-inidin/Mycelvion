//! Halts of K14 and keys of K18 for the domain, from what the trust kernel's library follows.

use std::sync::Arc;
use std::time::Instant;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::Problem;
use mycelvion_jose_pq::KeySet;
use mycelvion_trust::halt::{Follower, Use};
use mycelvion_trust::keys::Keys;

use crate::domain::ports::{Halts, KeySource};

impl Halts for Follower {
    fn check(&self, call: &Call, uses: &[Use<'_>]) -> Result<(), Problem> {
        self.check_use(call, uses)
    }
}

impl KeySource for Keys {
    fn of<'a>(&'a self, purpose: &'a str) -> Pending<'a, Result<Arc<KeySet>, Problem>> {
        Box::pin(Keys::of(self, purpose))
    }

    fn since<'a>(
        &'a self,
        purpose: &'a str,
        time: Instant,
    ) -> Pending<'a, Result<Arc<KeySet>, Problem>> {
        Box::pin(Keys::since(self, purpose, time.into()))
    }
}
