//! Failures of a call as problems of the caller: the origin stays, and nothing is answered in place
//! of the provider (ADR-0042).

use std::time::Duration;

use http::{HeaderMap, StatusCode};
use mycelvion_callctx::Call;
use mycelvion_contract::{Cause, Class, Operation, Problem};

use super::Client;

/// The reasons a caller reports when a provider fails or refuses that has none of its own.
pub(super) const PROVIDER: &str = "unavailable.provider";
pub(super) const REFUSAL: &str = "forbidden.denied";

/// A provider that did not answer, or an answer that cannot be used.
#[derive(Debug, thiserror::Error)]
#[error("{what}")]
struct Failure {
    what: String,
    #[source]
    cause: Cause,
}

impl Client {
    /// Reports a provider that did not answer, or time that ran out.
    pub(super) fn no_answer(&self, call: &Call, cause: impl Into<Cause>) -> Problem {
        let is_late = call.time_left() == Some(Duration::ZERO);
        let code = if is_late {
            "unavailable.deadline"
        } else {
            self.provider.failure
        };
        let failure = Failure {
            what: format!("{} did not answer", self.provider.workload),
            cause: cause.into(),
        };
        self.catalogue.problem(code).because(failure)
    }

    /// Reports an answer that does not match the contract; it is not used.
    pub(super) fn bad_answer(&self, operation: &Operation, cause: impl Into<Cause>) -> Problem {
        let failure = Failure {
            what: format!("{}, {}", self.provider.workload, operation.id()),
            cause: cause.into(),
        };
        let problem = self.catalogue.problem("internal.bad_response");
        problem.because(failure)
    }

    /// Turns the provider's error into one of the caller, keeping origin and hops.
    pub(super) fn pass_on(
        &self,
        operation: &Operation,
        status: StatusCode,
        headers: &HeaderMap,
        body: &[u8],
    ) -> Problem {
        let received = match Problem::read(status, headers, body) {
            Ok(received) => received,
            Err(error) => return self.bad_answer(operation, error),
        };
        let failure = self.provider.failure;
        let reason = match received.class() {
            Class::Forbidden => self.provider.refusal,
            // The caller's code decides what a refusal of its own request means; unhandled it is a
            // defect.
            Class::Invalid | Class::Conflict => "internal.unexpected",
            _ if received.has_reason("unavailable.not_built") => "unavailable.not_built",
            _ if received.has_reason("unavailable.deadline") => "unavailable.deadline",
            Class::Halted if failure == PROVIDER => "halted.provider",
            _ => failure,
        };
        let problem = self.catalogue.problem(reason);
        problem.via(&self.provider.workload, operation.id(), received)
    }
}
