//! The checks of a call before its request is read: who is calling, by which contract, in which
//! context, for whom, and during which halt.

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use http::request::Parts;
use mycelvion_callctx::{Call, Token, TokenFault};
use mycelvion_contract::{Callers, Operation, Problem};

use super::deadline::in_time;
use super::{Provided, Server, Visit};

/// The purpose of a run that an anonymous call starts.
const ANONYMOUS: &str = "system.anonymous";

impl Server {
    /// Finds the operation of a request and the values in its path.
    pub(super) fn find(
        &self,
        head: &Parts,
    ) -> Option<(&Provided, &Operation, HashMap<String, String>)> {
        self.parts.provided.iter().find_map(|provided| {
            let found = provided.contract.find(&head.method, head.uri.path());
            found.map(|(operation, path)| (provided, operation, path))
        })
    }

    /// Checks who is calling and in which context. The call is kept with the visit as far as it is
    /// known, also when it is refused.
    pub(super) async fn admit(
        &self,
        provided: &Provided,
        operation: &Operation,
        head: &Parts,
        visit: &mut Visit,
    ) -> Result<(), Problem> {
        let callers = operation.callers();
        let context = Call::read(&head.headers).map(|call| Call {
            caller: visit.caller.clone(),
            ..call
        });
        if callers == Callers::Anonymous {
            visit.call = Some(anonymous(visit.caller.as_deref(), context.ok()));
            return Ok(());
        }
        let Some(caller) = visit.caller.clone() else {
            let problem = self.problem("forbidden.identity");
            return Err(problem.because("no component certificate"));
        };
        visit.call = context.as_ref().ok().cloned();
        if !operation.allows(&caller) {
            return Err(self.problem("forbidden.edge"));
        }
        let mut call = context.map_err(|fault| {
            let problem = self.problem("invalid.context");
            problem.with_detail(fault.to_string()).because(fault)
        })?;
        if call.time_left() == Some(Duration::ZERO) {
            return Err(self.problem("unavailable.deadline"));
        }
        call = in_time(call);
        if callers.have_token() {
            let token = self.token(callers, head);
            call.token = self.within(call.time_left(), token).await??;
        }
        visit.call = Some(call.clone());
        match &self.parts.gate {
            Some(gate) if !provided.runs_during_halt(operation.id()) => gate.check(&call),
            _ => Ok(()),
        }
    }

    /// Checks the access token of a call that needs or allows one.
    async fn token(&self, callers: Callers, head: &Parts) -> Result<Option<Arc<Token>>, Problem> {
        let Some(verifier) = &self.parts.verifier else {
            return Err(self.parts.catalogue.unexpected("there is no verifier"));
        };
        let (code, fault) = match verifier.verify(head).await {
            Ok(None) if callers == Callers::PersonOrAgent => {
                let problem = self.problem("forbidden.identity");
                return Err(problem.because("no access token"));
            }
            Ok(token) => return Ok(token.map(Arc::new)),
            Err(fault @ TokenFault::Unverifiable(_)) => ("halted.provider", fault),
            Err(fault @ TokenFault::Overloaded(_)) => ("unavailable.overloaded", fault),
            Err(fault) => ("forbidden.identity", fault),
        };
        Err(self.problem(code).because(fault))
    }
}

/// Returns the context of an operation that needs none. A component keeps its run; for everybody
/// else a new run starts, so that the work behind the operation can be followed.
fn anonymous(caller: Option<&str>, context: Option<Call>) -> Call {
    let known = context.filter(|_| caller.is_some());
    known.map_or_else(
        || Call {
            caller: caller.map(str::to_owned),
            ..Call::start(ANONYMOUS)
        },
        in_time,
    )
}
