//! Turns contracts into a running HTTP server (I-21, ADR-0042). Every operation of a contract
//! exists from the first start; one without a handler answers `unavailable.not_built`. For every
//! request the server checks, in this order: the operation, the caller's certificate, the edge, the
//! call context, the token, halts, load, and the request itself. Then the handler runs, and its
//! answer is checked against the contract before it is sent.

mod admission;
mod message;
mod provided;
mod refused;

use std::sync::Arc;
use std::time::{Duration, Instant};

use bytes::Bytes;
use http::Response;
use http_body::Body;
use http_body_util::Full;
use mycelvion_callctx::{Call, Verifier};
use mycelvion_contract::{
    Callers, Catalogue, Cause, Class, Contract, Problem, Unusable, with_causes,
};
use tokio::sync::{OwnedSemaphorePermit, Semaphore};
use tokio::time::timeout;
use tokio_util::task::TaskTracker;
use tracing::{error, info, warn};

pub use message::{Answer, Request};
pub use provided::{Outcome, Provided};
pub use refused::{Recorder, RefusedCall};

/// The requests a server works on at a time; every server has limits (guideline 6).
const PLACES: usize = 256;

/// Decides whether a call may start at all: the halt state of K14.
pub trait Gate: Send + Sync {
    /// Lets a call pass.
    ///
    /// # Errors
    ///
    /// Returns a problem of class `halted` when the call must not start.
    fn check(&self, call: &Call) -> Result<(), Problem>;
}

/// The parts of a server do not fit together. That is a mistake in the program.
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct Mismatch(String);

impl From<Unusable> for Mismatch {
    fn from(unusable: Unusable) -> Self {
        Self(unusable.to_string())
    }
}

/// What a server is made of.
pub struct Parts {
    /// The component's own error catalogue.
    pub catalogue: Arc<Catalogue>,
    /// The contracts with their handlers.
    pub provided: Vec<Provided>,
    /// Checks access tokens. It is needed as soon as one operation takes a token.
    pub verifier: Option<Verifier>,
    /// Is asked before every operation. Only components that must work during a halt, or that
    /// check halts themselves, have none.
    pub gate: Option<Arc<dyn Gate>>,
    /// Writes the reason of a refusal into the evidence chain. Only the trust kernel below the
    /// evidence chain has none.
    pub recorder: Option<Arc<dyn Recorder>>,
}

/// Answers the requests for the contracts of one component.
pub struct Server {
    parts: Parts,
    places: Arc<Semaphore>,
    work: TaskTracker,
}

/// What is known about a request while it passes the checks.
struct Visit {
    operation: String,
    /// The name in the caller's certificate.
    caller: Option<String>,
    call: Option<Call>,
}

impl Server {
    /// Puts the parts together. Every handler must belong to an operation, and a contract with
    /// tokens needs a verifier.
    ///
    /// # Errors
    ///
    /// Returns [`Mismatch`] when the parts do not fit.
    pub fn new(parts: Parts) -> Result<Self, Mismatch> {
        for provided in &parts.provided {
            provided.check()?;
            let mut operations = provided.contract.operations().iter();
            let with_token = operations.find(|operation| operation.callers().have_token());
            if let (Some(operation), None) = (with_token, &parts.verifier) {
                let id = operation.id();
                let reason = format!("{id} takes access tokens, but there is no verifier");
                return Err(Mismatch(reason));
            }
        }
        Ok(Self {
            parts,
            places: Arc::new(Semaphore::new(PLACES)),
            work: TaskTracker::new(),
        })
    }

    /// Limits the requests the server works on at a time. One more is refused at once.
    #[must_use]
    pub fn with_places(mut self, places: usize) -> Self {
        self.places = Arc::new(Semaphore::new(places));
        self
    }

    /// Reports whether an operation can be called without a certificate; the TLS settings of the
    /// listener depend on it.
    #[must_use]
    pub fn allows_anonymous(&self) -> bool {
        let mut operations = self.contracts().flat_map(Contract::operations);
        operations.any(|operation| operation.callers() == Callers::Anonymous)
    }

    /// Returns the contracts the server provides.
    pub fn contracts(&self) -> impl Iterator<Item = &Contract> {
        self.parts.provided.iter().map(|each| &each.contract)
    }

    /// Answers a request. The caller is the name in the certificate of the peer. When the peer
    /// leaves, the work goes on to its end, so that nothing stops between two steps that belong
    /// together.
    pub async fn answer<B>(
        self: &Arc<Self>,
        caller: Option<&str>,
        request: http::Request<B>,
    ) -> Response<Full<Bytes>>
    where
        B: Body<Data = Bytes> + Send + 'static,
        B::Error: Into<Cause>,
    {
        let server = Arc::clone(self);
        let visit = Visit {
            operation: "unknown".to_owned(),
            caller: caller.map(str::to_owned),
            call: None,
        };
        let work = async move { server.handle(visit, request).await };
        match self.work.spawn(work).await {
            Ok(answer) => answer,
            Err(error) => {
                error!(error = with_causes(&error), "request not answered");
                sent(&self.parts.catalogue.unexpected(error))
            }
        }
    }

    /// Waits until all work has ended, also that whose callers have left.
    pub(crate) async fn finished(&self) {
        self.work.close();
        self.work.wait().await;
    }

    async fn handle<B>(&self, mut visit: Visit, request: http::Request<B>) -> Response<Full<Bytes>>
    where
        B: Body<Data = Bytes> + Send,
        B::Error: Into<Cause>,
    {
        let started = Instant::now();
        let mut outcome = self.pass(&mut visit, request).await;
        if let Err(problem) = outcome {
            outcome = Err(self.record(&visit, problem).await);
        }
        report(&visit, started.elapsed(), &outcome);
        outcome.map_or_else(|problem| sent(&problem), Answer::into_response)
    }

    /// Takes a request through all checks to its handler.
    async fn pass<B>(&self, visit: &mut Visit, request: http::Request<B>) -> Outcome
    where
        B: Body<Data = Bytes> + Send,
        B::Error: Into<Cause>,
    {
        let (head, body) = request.into_parts();
        let Some((provided, operation, path)) = self.find(&head) else {
            return Err(self.problem("invalid.not_found"));
        };
        operation.id().clone_into(&mut visit.operation);
        self.admit(provided, operation, &head, visit).await?;
        let place = Arc::clone(&self.places).try_acquire_owned();
        let place = place.map_err(|_| self.problem("unavailable.overloaded"))?;
        let Some(call) = visit.call.clone() else {
            return Err(self.parts.catalogue.unexpected("a call without a context"));
        };
        let request = message::read(operation, head, body, path, call).await;
        let request = request.map_err(|reason| {
            let problem = self.problem("invalid.request");
            problem.with_detail(reason.clone()).because(reason)
        })?;
        let limit = request.call.time_left();
        let Some(work) = provided.start(request) else {
            return Err(self.problem("unavailable.not_built"));
        };
        let answer = self.run(work, place, limit, visit).await;
        let answer = answer.map_err(|problem| self.own(problem))?;
        match answer.check(operation) {
            Ok(()) => Ok(answer),
            Err(reason) => Err(self.parts.catalogue.unexpected(reason)),
        }
    }

    /// Runs a handler in a task of its own, which keeps its place until it has ended. The caller
    /// waits no longer than its deadline allows.
    async fn run(
        &self,
        work: impl Future<Output = Outcome> + Send + 'static,
        place: OwnedSemaphorePermit,
        limit: Option<Duration>,
        visit: &Visit,
    ) -> Outcome {
        let running = self.work.spawn(async move {
            let _place = place;
            work.await
        });
        let ended = match limit {
            Some(limit) => timeout(limit, running).await,
            None => Ok(running.await),
        };
        match ended {
            Ok(Ok(outcome)) => outcome,
            Ok(Err(panic)) => {
                error!(operation = visit.operation, "handler panicked");
                Err(self.parts.catalogue.unexpected(panic))
            }
            Err(late) => Err(self.problem("unavailable.deadline").because(late)),
        }
    }

    fn problem(&self, code: &str) -> Problem {
        self.parts.catalogue.problem(code)
    }

    /// Lets only problems of the component's own catalogue leave.
    fn own(&self, problem: Problem) -> Problem {
        match self.parts.catalogue.entry_of(&problem) {
            Some(_) => problem,
            None => self.parts.catalogue.unexpected(problem),
        }
    }
}

/// Returns a problem in the form the connection sends.
fn sent(problem: &Problem) -> Response<Full<Bytes>> {
    problem.answer().map(Full::new)
}

/// Writes the log line of a request, without its content.
fn report(visit: &Visit, duration: Duration, outcome: &Outcome) {
    let operation = visit.operation.as_str();
    let caller = visit.caller.as_deref().unwrap_or_default();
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
