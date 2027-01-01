//! Turns contracts into a running HTTP server (I-21, ADR-0042). Every operation of a contract
//! exists from the first start; one without a handler answers `unavailable.not_built`. For every
//! request the server checks, in this order: the operation, the caller's certificate, the edge, the
//! call context, the token, halts, load, and the request itself. Then the handler runs, and its
//! answer is checked against the contract before it is sent.

mod admission;
mod deadline;
mod message;
mod provided;
mod refused;
mod report;
mod visit;

use std::sync::Arc;
use std::time::Duration;

use bytes::Bytes;
use http::Response;
use http_body::Body;
use http_body_util::Full;
use hyper::body::Incoming;
use mycelvion_callctx::{Call, Pending, Verifier};
use mycelvion_contract::{Callers, Catalogue, Cause, Contract, Problem, Unusable, with_causes};
use tokio::sync::{OwnedSemaphorePermit, Semaphore};
use tokio::time::timeout;
use tokio_util::task::TaskTracker;
use tracing::error;

use crate::Host;
use crate::telemetry::Telemetry;

pub use deadline::in_time;
pub use message::{Answer, Request, Unread};
pub use provided::{Outcome, Provided};
pub use refused::{Recorder, RefusedCall};
pub use visit::{Accounts, Visit};

/// The requests a server works on at a time; every server has limits (guideline 6).
const PLACES: usize = 256;

/// The reason for every answer of a unit whose component is not there yet, except about its health
/// (K18 LLD 5.6).
const STARTING: &str = "unavailable.starting";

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
    accounts: Accounts,
    /// The reason for the answer to a request for an operation that no contract has.
    unknown: &'static str,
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
        let catalogue = Arc::clone(&parts.catalogue);
        let accounts = Accounts::new(catalogue, parts.recorder.clone(), Telemetry::default());
        Ok(Self {
            parts,
            places: Arc::new(Semaphore::new(PLACES)),
            work: TaskTracker::new(),
            accounts,
            unknown: "invalid.not_found",
        })
    }

    /// Measures every request from now on.
    pub(crate) fn reporting_to(mut self, telemetry: Telemetry) -> Self {
        self.accounts = self.accounts.reporting_to(telemetry);
        self
    }

    /// Answers requests for all other operations as a unit that is still starting.
    pub(crate) fn before_the_component(mut self) -> Self {
        self.unknown = STARTING;
        self
    }

    /// Limits the requests the server works on at a time. One more is refused at once.
    #[must_use]
    pub fn with_places(mut self, places: usize) -> Self {
        self.places = Arc::new(Semaphore::new(places));
        self
    }

    /// Reports whether a request is for one of the operations.
    pub(crate) fn provides<B>(&self, request: &http::Request<B>) -> bool {
        let (method, path) = (request.method(), request.uri().path());
        self.contracts()
            .any(|contract| contract.find(method, path).is_some())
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
        let visit = Visit::new("unknown", caller);
        let work = async move { server.handle(visit, request).await };
        match self.work.spawn(work).await {
            Ok(answer) => answer,
            Err(error) => {
                error!(error = with_causes(&error), "request not answered");
                sent(&self.parts.catalogue.unexpected(error))
            }
        }
    }

    async fn handle<B>(&self, mut visit: Visit, request: http::Request<B>) -> Response<Full<Bytes>>
    where
        B: Body<Data = Bytes> + Send,
        B::Error: Into<Cause>,
    {
        match self.pass(&mut visit, request).await {
            Ok(answer) => {
                self.accounts.answered(&visit, answer.status());
                answer.into_response()
            }
            Err(problem) => {
                let problem = self.accounts.record(&visit, problem).await;
                self.accounts.failed(&visit, &problem);
                sent(&problem)
            }
        }
    }

    /// Takes a request through all checks to its handler.
    async fn pass<B>(&self, visit: &mut Visit, request: http::Request<B>) -> Outcome
    where
        B: Body<Data = Bytes> + Send,
        B::Error: Into<Cause>,
    {
        let (head, body) = request.into_parts();
        let Some((provided, operation, path)) = self.find(&head) else {
            return Err(self.problem(self.unknown));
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
        let answer = answer.map_err(|problem| own(&self.parts.catalogue, problem))?;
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
        match self.within(limit, running).await? {
            Ok(outcome) => outcome,
            Err(panic) => {
                error!(operation = visit.operation, "handler panicked");
                Err(self.parts.catalogue.unexpected(panic))
            }
        }
    }

    /// Waits for something no longer than a call has time.
    async fn within<T>(
        &self,
        limit: Option<Duration>,
        work: impl Future<Output = T>,
    ) -> Result<T, Problem> {
        let Some(limit) = limit else {
            return Ok(work.await);
        };
        let ended = timeout(limit, work).await;
        ended.map_err(|late| self.problem("unavailable.deadline").because(late))
    }

    fn problem(&self, code: &str) -> Problem {
        self.parts.catalogue.problem(code)
    }
}

/// Lets only problems of the component's own catalogue leave.
fn own(catalogue: &Catalogue, problem: Problem) -> Problem {
    match catalogue.entry_of(&problem) {
        Some(_) => problem,
        None => catalogue.unexpected(problem),
    }
}

impl Host for Server {
    fn respond(
        self: Arc<Self>,
        caller: Option<Arc<str>>,
        request: http::Request<Incoming>,
    ) -> Pending<'static, Response<Full<Bytes>>> {
        Box::pin(async move { self.answer(caller.as_deref(), request).await })
    }

    fn finish(&self) -> Pending<'_, ()> {
        self.work.close();
        Box::pin(self.work.wait())
    }

    fn allows_anonymous(&self) -> bool {
        let mut operations = self.contracts().flat_map(Contract::operations);
        operations.any(|operation| operation.callers() == Callers::Anonymous)
    }
}

/// Returns a problem in the form the connection sends.
fn sent(problem: &Problem) -> Response<Full<Bytes>> {
    problem.answer().map(Full::new)
}
