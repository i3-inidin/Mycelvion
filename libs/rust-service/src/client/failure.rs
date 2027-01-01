//! Failures of a call as problems of the caller: the origin stays, and nothing is answered in place
//! of the provider (ADR-0042).

use std::time::Duration;

use http::response::Parts;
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
    /// Returns the problem of a caller that lacks something of the provider, such as a state that
    /// it follows. It names the provider, so that the health of a unit can say whom it waits for.
    #[must_use]
    pub fn missing(&self, reason: impl Into<Cause>) -> Problem {
        self.failed(self.provider.failure, reason)
    }

    /// Reports a provider that did not answer, or time that ran out.
    pub(super) fn no_answer(&self, call: &Call, cause: impl Into<Cause>) -> Problem {
        let failure = Failure {
            what: format!("{} did not answer", self.provider.workload),
            cause: cause.into(),
        };
        if call.time_left() != Some(Duration::ZERO) {
            return self.missing(failure);
        }
        // The caller had too little time, so the provider may be as well as ever.
        let problem = self.catalogue.problem("unavailable.deadline");
        problem.because(failure)
    }

    /// Reports an answer that does not match the contract; it is not used.
    pub(super) fn bad_answer(&self, operation: &Operation, cause: impl Into<Cause>) -> Problem {
        let failure = Failure {
            what: format!("{}, {}", self.provider.workload, operation.id()),
            cause: cause.into(),
        };
        self.failed("internal.bad_response", failure)
    }

    /// Returns the problem of the caller for a failure of the provider.
    fn failed(&self, code: &str, reason: impl Into<Cause>) -> Problem {
        let problem = self.catalogue.problem(code);
        problem
            .with_provider(&self.provider.workload)
            .because(reason)
    }

    /// Turns the provider's error into one of the caller, keeping origin and hops. A provider that
    /// had less time than the run of the caller was too slow for the time it always gets. That is
    /// its failure, whether it says so itself or stays silent.
    pub(super) fn pass_on(
        &self,
        operation: &Operation,
        head: &Parts,
        body: &[u8],
        ends_with_run: bool,
    ) -> Problem {
        let received = match Problem::read(head.status, &head.headers, body) {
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
            _ if ends_with_run && received.has_reason("unavailable.deadline") => {
                "unavailable.deadline"
            }
            Class::Halted if failure == PROVIDER => "halted.provider",
            _ => failure,
        };
        let problem = self.catalogue.problem(reason);
        problem.via(&self.provider.workload, operation.id(), received)
    }
}
