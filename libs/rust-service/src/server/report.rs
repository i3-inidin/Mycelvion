//! What the log and K15 learn about a request, without its content.

use mycelvion_contract::{Class, with_causes};
use tracing::{error, info, warn};

use super::{Outcome, Server, Visit};
use crate::telemetry::{Begin, Step};

impl Server {
    /// Measures a request and writes its log line.
    pub(super) fn report(&self, visit: &Visit, begin: Begin, outcome: &Outcome) {
        let operation = visit.operation.as_str();
        let caller = visit.caller.as_deref().unwrap_or_default();
        let duration = begin.elapsed();
        self.telemetry.served(&Step {
            operation,
            peer: caller,
            call: visit.call.as_ref(),
            begin,
            duration,
            problem: outcome.as_ref().err(),
        });
        let run = visit.call.as_ref().map_or("", |call| call.run.as_str());
        let trace = visit.call.as_ref().map_or("", |call| call.trace.id());
        let ms = u64::try_from(duration.as_millis()).unwrap_or(u64::MAX);
        let problem = match outcome {
            Ok(answer) => {
                let status = answer.status().as_u16();
                info!(
                    operation,
                    caller, run, trace, status, ms, "request answered"
                );
                return;
            }
            Err(problem) => problem,
        };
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
}
