//! Refusals in the evidence chain: the caller learns only the class of an error, so its reason must
//! be recorded before the answer leaves (interface catalogue 5).

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Problem, with_causes};
use mycelvion_wire::EvidenceRef;
use tracing::error;

use super::{Accounts, Visit, own};

/// A call that ended without its result.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RefusedCall {
    /// The `operationId`.
    pub operation: String,
    /// The code the caller gets.
    pub code: String,
    /// The code of the first cause when it lies in another component.
    pub origin: Option<String>,
}

/// Writes refusals into the evidence chain.
pub trait Recorder: Send + Sync {
    /// Records a refusal in the context of the refused call. It returns the entry the caller may
    /// refer to, or `None` when the record is not part of the evidence chain itself.
    ///
    /// An error is a problem of the component's own catalogue, normally `halted.evidence`.
    fn refused<'a>(
        &'a self,
        call: &'a Call,
        refused: RefusedCall,
    ) -> Pending<'a, Result<Option<EvidenceRef>, Problem>>;
}

impl Accounts {
    /// Records the reason of a problem when its code asks for it and no entry of the handler holds
    /// it yet. If the entry cannot be written, the component halts instead of refusing without a
    /// trace (I-03): the problem that comes back is the one to answer with.
    pub async fn record(&self, visit: &Visit, problem: Problem) -> Problem {
        let entry = self.catalogue.entry_of(&problem);
        let is_needed = entry.is_some_and(|entry| entry.needs_evidence);
        let (Some(recorder), Some(call)) = (&self.recorder, &visit.call) else {
            return problem;
        };
        if !is_needed || problem.evidence().is_some() {
            return problem;
        }
        // The entry is needed even when the caller has no time left; the writer has its own limit.
        let call = Call {
            deadline: None,
            ..call.clone()
        };
        let is_passed_on = !problem.hops().is_empty();
        let refused = RefusedCall {
            operation: visit.operation.clone(),
            code: problem.code().to_owned(),
            origin: is_passed_on.then(|| problem.origin().code),
        };
        match recorder.refused(&call, refused).await {
            Ok(Some(evidence)) => problem.with_evidence(evidence),
            Ok(None) => problem,
            Err(failure) => {
                let (operation, run) = (visit.operation.as_str(), call.run.as_str());
                let (code, reason) = (problem.code(), with_causes(&problem));
                error!(
                    operation,
                    run,
                    code,
                    error = reason,
                    "refusal without evidence"
                );
                own(&self.catalogue, failure)
            }
        }
    }
}
