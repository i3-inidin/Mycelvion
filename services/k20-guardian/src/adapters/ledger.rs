//! The state of action tokens at K19 (contract k19.action-token.v1, K20 LLD 2, step 2). K19 answers
//! this during a halt, too.

use std::time::Duration;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Problem, Unusable};
use mycelvion_service::{Client, Input, Provider};
use mycelvion_wire::Id;
use serde::Deserialize;

use crate::domain::ports::{Ledger, State};

/// The interface of K19.
pub const CONTRACT: &[u8] = include_bytes!("generated/k19.action-token.v1.json");

/// Why the guardian asks: its own check, not what the sender wants to do.
const PURPOSE: &str = "system.revocations";

const TIMEOUT: Duration = Duration::from_secs(2);

/// Describes K19 for a client. Whatever keeps K19 from answering stops the request.
///
/// # Errors
///
/// Returns [`Unusable`] when the contract cannot be read.
pub fn provider(address: &str) -> Result<Provider, Unusable> {
    let provider = Provider::new("k19", address, CONTRACT)?;
    let provider = provider.failing_as("halted.provider");
    Ok(provider.refusing_as("halted.provider").within(TIMEOUT))
}

/// Asks K19.
pub struct TokenStates(Client);

impl TokenStates {
    /// Takes the client for [`provider`].
    #[must_use]
    pub fn new(calls: Client) -> Self {
        Self(calls)
    }
}

/// The part of K19's answer that decides.
#[derive(Deserialize)]
struct Answer {
    state: Standing,
    epoch: u64,
    /// Is missing when the time of the token is over.
    reason: Option<String>,
}

#[derive(Deserialize)]
#[serde(rename_all = "snake_case")]
enum Standing {
    Reserved,
    Consumed,
    Invalid,
}

impl From<Answer> for State {
    fn from(answer: Answer) -> Self {
        let Answer { epoch, reason, .. } = answer;
        match answer.state {
            Standing::Reserved => Self::Open,
            Standing::Consumed => Self::Consumed { epoch },
            Standing::Invalid if reason.is_some() => Self::Revoked,
            Standing::Invalid => Self::Expired,
        }
    }
}

impl Ledger for TokenStates {
    fn state<'a>(&'a self, call: &'a Call, token: &'a Id) -> Pending<'a, Result<State, Problem>> {
        let call = Call {
            purpose: PURPOSE.to_owned(),
            ..call.on_own_account()
        };
        Box::pin(async move {
            let input = Input::new().path("jti", token.as_str());
            let answer = self.0.call::<Answer>(&call, "getTokenState", input).await;
            match answer {
                Ok(answer) => Ok(answer.into()),
                Err(problem) if is_unknown(&problem) => Ok(State::Open),
                Err(problem) => Err(problem),
            }
        })
    }
}

/// Reports whether K19 does not know the token. Then K11 cannot have consumed it there.
fn is_unknown(problem: &Problem) -> bool {
    let answer = problem.received();
    answer.is_some_and(|answer| answer.has_reason("invalid.not_found"))
}
