//! What the log and K15 learn about a request, without its content.

use http::StatusCode;
use mycelvion_contract::{Class, Problem, with_causes};
use tracing::{error, info, warn};

use super::{Accounts, STARTING, Visit};
use crate::telemetry::Step;

impl Accounts {
    /// Measures a request that has got what it asked for, and writes its log line.
    pub fn answered(&self, visit: &Visit, status: StatusCode) {
        let ms = self.measure(visit, None);
        let (run, trace) = context(visit);
        let (operation, caller) = (visit.operation.as_str(), caller(visit));
        let status = status.as_u16();
        info!(
            operation,
            caller, run, trace, status, ms, "request answered"
        );
    }

    /// Measures a request that was answered with an error, and writes its log line.
    pub fn failed(&self, visit: &Visit, problem: &Problem) {
        let ms = self.measure(visit, Some(problem));
        let (run, trace) = context(visit);
        let (operation, caller) = (visit.operation.as_str(), caller(visit));
        let (status, code, origin) = (problem.status().as_u16(), problem.code(), problem.origin());
        let (origin, error) = (origin.code.as_str(), with_causes(problem));
        if problem.class() == Class::Internal {
            error!(
                operation,
                caller, run, trace, status, ms, code, origin, error, "request answered"
            );
        } else {
            warn!(
                operation,
                caller, run, trace, status, ms, code, origin, error, "request answered"
            );
        }
    }

    /// Reports the step to K15 and returns its milliseconds. Calls that come too early are
    /// reported by their callers. Reported here, too, they would make a fault of every start.
    fn measure(&self, visit: &Visit, problem: Option<&Problem>) -> u64 {
        let duration = visit.begin.elapsed();
        if !problem.is_some_and(|problem| problem.has_reason(STARTING)) {
            self.telemetry.served(&Step {
                operation: &visit.operation,
                peer: caller(visit),
                call: visit.call.as_ref(),
                begin: visit.begin,
                duration,
                problem,
            });
        }
        u64::try_from(duration.as_millis()).unwrap_or(u64::MAX)
    }
}

fn caller(visit: &Visit) -> &str {
    visit.caller.as_deref().unwrap_or_default()
}

/// Returns run and trace, as far as they are known.
fn context(visit: &Visit) -> (&str, &str) {
    let call = visit.call.as_ref();
    call.map_or(("", ""), |call| (call.run.as_str(), call.trace.id()))
}
