//! One request to a provider, as a step of its own in the run. Its end is reported, whatever it is.

use mycelvion_callctx::Call;
use mycelvion_contract::{Operation, Problem};

use super::Client;
use crate::telemetry::{Begin, Step};

/// A request that is under way.
pub(super) struct Attempt<'a> {
    client: &'a Client,
    operation: &'a Operation,
    call: Call,
    begin: Begin,
}

impl Client {
    /// Begins a step below the one that needs the answer.
    pub(super) fn attempt<'a>(&'a self, call: &Call, operation: &'a Operation) -> Attempt<'a> {
        Attempt {
            client: self,
            operation,
            call: Call {
                trace: call.trace.next_step(),
                ..call.clone()
            },
            begin: Begin::now(),
        }
    }
}

impl Attempt<'_> {
    /// Returns the context the provider gets.
    pub(super) fn call(&self) -> &Call {
        &self.call
    }

    /// Reports how the request ended, and passes its outcome on.
    pub(super) fn end<T>(&self, outcome: Result<T, Problem>) -> Result<T, Problem> {
        self.client.telemetry.called(&Step {
            operation: self.operation.id(),
            peer: self.client.provider.workload(),
            call: Some(&self.call),
            begin: self.begin,
            duration: self.begin.elapsed(),
            problem: outcome.as_ref().err(),
        });
        outcome
    }
}
