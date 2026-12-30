//! The legal holds of K17 for the domain (K17 LLD 3.1).

use std::time::Duration;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::Cause;
use mycelvion_service::{Base, Client, Input, Provider};
use serde::Deserialize;

use crate::domain::Refusal;
use crate::domain::destruction::LegalHolds;

/// The generated contract of K17.
pub const CONTRACT: &[u8] = include_bytes!("../api/generated/k17.privacy.v1.json");

const PURPOSE: &str = "system.data-requests";

/// The time for an answer. The caller has five seconds for the whole destruction.
const TIMEOUT: Duration = Duration::from_secs(2);

/// What the caller learns whenever K17 does not say which holds there are.
const UNKNOWN: &str = "halted.provider";

/// Asks K17 for every destruction again.
pub struct Holds {
    calls: Client,
}

/// A hold, as far as K18 needs it.
#[derive(Deserialize)]
struct Hold {
    holders: Vec<String>,
}

impl Holds {
    /// Prepares the connection with K17. The setting is `K17_ADDRESS`.
    ///
    /// # Errors
    ///
    /// Returns why no client for K17 can be made.
    pub fn new(base: &mut Base) -> Result<Self, Cause> {
        let provider = Provider::new("k17", &base.settings.address("K17_ADDRESS"), CONTRACT)?;
        let provider = provider.failing_as(UNKNOWN).refusing_as(UNKNOWN);
        let calls = base.client(provider.within(TIMEOUT))?;
        Ok(Self { calls })
    }
}

impl LegalHolds for Holds {
    fn holders<'a>(
        &'a self,
        call: &'a Call,
        person: &'a str,
    ) -> Pending<'a, Result<Vec<String>, Refusal>> {
        Box::pin(async move {
            let call = Call {
                purpose: PURPOSE.to_owned(),
                ..call.on_own_account()
            };
            let input = Input::new().query("pseudonym", person);
            let holds = self.calls.call(&call, "checkLegalHolds", input).await;
            let holds: Vec<Hold> = holds?;
            Ok(holds.into_iter().flat_map(|hold| hold.holders).collect())
        })
    }
}
