//! The halts of K14 for the domain, from the state that the unit follows.

use mycelvion_callctx::Call;
use mycelvion_contract::Problem;
use mycelvion_trust::halt::{Follower, Scope};

use crate::domain::admission::Halts;

impl Halts for Follower {
    fn check(&self, call: &Call) -> Result<(), Problem> {
        self.check_use(call, &[])
    }

    fn halted_keys(&self) -> Vec<String> {
        self.halted(Scope::Key)
    }
}
