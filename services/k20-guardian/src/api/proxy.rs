//! The proxy before the tool. K11 sends requests in the form of the tool, and every answer says in
//! one header whether it is that of the tool (K20 LLD 2.3; contract k20.stop.v1).

mod senders;

use std::sync::Arc;
use std::time::Duration;

use bytes::Bytes;
use http::header::CONNECTION;
use http::request::Parts;
use http::{HeaderMap, HeaderName, HeaderValue, Request, Response};
use http_body::Body;
use http_body_util::{BodyExt, Full, LengthLimitError, Limited};
use hyper::body::Incoming;
use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Catalogue, Cause, Problem, with_causes};
use mycelvion_service::{Accounts, Host, Telemetry, Visit};
use serde_json::{Map, Value, json};
use tokio::sync::{OwnedSemaphorePermit, Semaphore};
use tokio::time::timeout;
use tokio_util::task::TaskTracker;
use tracing::error;

pub use senders::Senders;

use crate::domain::block::Block;
use crate::domain::guard::{Failure, Guard, Outcome, last_part};
use crate::domain::rest::{Arrived, MAX_BODY};
use crate::domain::token::Claims;

/// Says what became of a request. Only the guardian sets it.
pub const HEADER: HeaderName = HeaderName::from_static("mycelvion-guardian");

/// The name of the requests in log, evidence and measurements.
const OPERATION: &str = "forward";

/// The requests that the guardian works on at a time. One more is refused at once.
const PLACES: usize = 64;

/// How long a body may take to arrive.
const READ: Duration = Duration::from_secs(30);

/// Nobody knows what the tool has done.
const NO_ANSWER: &str = "unavailable.no_answer";

/// What concerns only the connection to the tool (RFC 9110, 7.6.1), and the length, which the
/// answer to the sender gets anew.
const OF_CONNECTION: [&str; 8] = [
    "connection",
    "content-length",
    "keep-alive",
    "proxy-connection",
    "te",
    "trailer",
    "transfer-encoding",
    "upgrade",
];

/// The start of the names of our own headers.
const MYCELVION: &str = "mycelvion-";

/// Takes the requests to the tool.
pub struct Proxy {
    guard: Guard,
    /// The units that may send.
    senders: Senders,
    catalogue: Arc<Catalogue>,
    accounts: Accounts,
    telemetry: Telemetry,
    places: Arc<Semaphore>,
    work: TaskTracker,
}

impl Proxy {
    /// Puts the parts together.
    #[must_use]
    pub fn new(
        guard: Guard,
        senders: Senders,
        catalogue: Arc<Catalogue>,
        accounts: Accounts,
        telemetry: Telemetry,
    ) -> Self {
        Self {
            guard,
            senders,
            catalogue,
            accounts,
            telemetry,
            places: Arc::new(Semaphore::new(PLACES)),
            work: TaskTracker::new(),
        }
    }

    /// Answers a request. When the sender leaves, the work goes on to its end: it could be between
    /// the mark on the token and the answer of the tool.
    async fn answer(self: Arc<Self>, caller: Option<Arc<str>>, request: Request<Incoming>) -> Told {
        let proxy = Arc::clone(&self);
        let work = async move { proxy.handle(caller.as_deref(), request).await };
        match self.work.spawn(work).await {
            Ok(answer) => answer,
            Err(panic) => {
                error!(error = with_causes(&panic), "request not answered");
                told(&self.catalogue.problem(NO_ANSWER), None, "unanswered")
            }
        }
    }

    async fn handle<B>(&self, caller: Option<&str>, request: Request<B>) -> Told
    where
        B: Body<Data = Bytes> + Send,
        B::Error: Into<Cause>,
    {
        let (head, body) = request.into_parts();
        if senders::is_question(&head) {
            return self.tell(caller, &head.headers).await;
        }
        let mut visit = Visit::new(OPERATION, caller);
        let outcome = match self.admit(&mut visit, &head.headers) {
            Ok((call, _place)) => self.pass(&call, &head, body).await,
            Err(problem) => Outcome::Stopped(Failure {
                problem,
                token: None,
            }),
        };
        let (problem, token, what) = match outcome {
            Outcome::Forwarded(answer) => {
                self.accounts.answered(&visit, answer.status());
                return forwarded(answer);
            }
            Outcome::Stopped(Failure { problem, token }) => {
                let problem = self.accounts.record(&visit, problem).await;
                (problem, token, "stopped")
            }
            Outcome::Unanswered(Failure { problem, token }) => {
                (self.unanswered(&visit, problem).await, token, "unanswered")
            }
        };
        self.accounts.failed(&visit, &problem);
        if let Some(claims) = &token {
            self.count(claims, &problem);
        }
        told(&problem, token.as_ref(), what)
    }

    /// Counts for K15 what an agent wanted and did not get. The accounts cannot know the agent, as
    /// only the action token names it.
    fn count(&self, claims: &Claims, problem: &Problem) {
        let Some(agent) = claims.agent() else { return };
        let tool = claims.tool.split('@').next().unwrap_or_default();
        self.telemetry
            .refused(agent.as_str(), tool, &claims.action, problem.code());
    }

    /// Writes down that nobody knows what the tool has done. The sender learns this also when the
    /// evidence chain does not: what was sent cannot be taken back.
    async fn unanswered(&self, visit: &Visit, problem: Problem) -> Problem {
        let recorded = self.accounts.record(visit, problem).await;
        if recorded.has_reason(NO_ANSWER) {
            return recorded;
        }
        self.catalogue.problem(NO_ANSWER).because(recorded)
    }

    /// Checks who sends and in which context, and gives the request a place.
    fn admit(
        &self,
        visit: &mut Visit,
        headers: &HeaderMap,
    ) -> Result<(Call, OwnedSemaphorePermit), Problem> {
        let problem = |code| self.catalogue.problem(code);
        let context = Call::read(headers).map(|call| Call {
            caller: visit.caller.clone(),
            ..call
        });
        visit.call = context.as_ref().ok().cloned();
        let Some(caller) = &visit.caller else {
            let problem = problem("forbidden.identity");
            return Err(problem.because("no component certificate"));
        };
        if !self.senders.has(caller) {
            return Err(problem("forbidden.edge"));
        }
        let call = context.map_err(|fault| {
            let problem = problem("invalid.context").with_detail(fault.to_string());
            problem.because(fault)
        })?;
        if call.time_left() == Some(Duration::ZERO) {
            return Err(problem("unavailable.deadline"));
        }
        let place = Arc::clone(&self.places).try_acquire_owned();
        let place = place.map_err(|_| problem("unavailable.overloaded"))?;
        Ok((call, place))
    }

    /// Reads the body and gives the whole request to the guard.
    async fn pass<B>(&self, call: &Call, head: &Parts, body: B) -> Outcome
    where
        B: Body<Data = Bytes> + Send,
        B::Error: Into<Cause>,
    {
        let body = match collect(body).await {
            Ok(body) => body,
            Err(block) => return self.guard.block(call, &head.headers, block).await,
        };
        let arrived = Arrived {
            method: &head.method,
            uri: &head.uri,
            headers: &head.headers,
            body: &body,
        };
        self.guard.pass(call, arrived).await
    }
}

impl Host for Proxy {
    fn respond(
        self: Arc<Self>,
        caller: Option<Arc<str>>,
        request: Request<Incoming>,
    ) -> Pending<'static, Told> {
        Box::pin(self.answer(caller, request))
    }

    fn finish(&self) -> Pending<'_, ()> {
        self.work.close();
        Box::pin(self.work.wait())
    }
}

/// An answer to a sender.
type Told = Response<Full<Bytes>>;

/// Reads a body within the limits of size and time. Headers after it would be a second place for
/// everything that was checked before.
async fn collect<B>(body: B) -> Result<Bytes, Block>
where
    B: Body<Data = Bytes> + Send,
    B::Error: Into<Cause>,
{
    match timeout(READ, Limited::new(body, MAX_BODY).collect()).await {
        Ok(Ok(whole)) if whole.trailers().is_some() => Err(Block::unsupported("header")),
        Ok(Ok(whole)) => Ok(whole.to_bytes()),
        Ok(Err(error)) if error.is::<LengthLimitError>() => Err(Block::unsupported("size")),
        Ok(Err(error)) => Err(Block::unsupported("framing").because(&error)),
        Err(late) => Err(Block::unsupported("framing").because(&late)),
    }
}

/// Returns the answer of the tool without what concerns only its connection, and without anything
/// with which it could speak in the name of the platform.
fn forwarded(answer: Response<Bytes>) -> Told {
    let (head, body) = answer.into_parts();
    let options = head.headers.get_all(CONNECTION).iter();
    let options = options.filter_map(|value| value.to_str().ok());
    let options = options.flat_map(|text| text.split(',').map(str::trim));
    let dropped: Vec<&str> = OF_CONNECTION.into_iter().chain(options).collect();
    let is_dropped = |name: &str| {
        let is_it = |other: &&str| name.eq_ignore_ascii_case(other);
        name.starts_with(MYCELVION) || dropped.iter().any(is_it)
    };

    let mut answer = Response::new(Full::new(body));
    *answer.status_mut() = head.status;
    for (name, value) in &head.headers {
        if !is_dropped(name.as_str()) {
            answer.headers_mut().append(name, value.clone());
        }
    }
    let what = HeaderValue::from_static("forwarded");
    answer.headers_mut().insert(HEADER, what);
    answer
}

/// Returns a problem in place of the answer of the tool.
fn told(problem: &Problem, token: Option<&Claims>, what: &'static str) -> Told {
    let mut answer = problem.answer();
    if let Ok(mut body) = serde_json::from_slice::<Map<String, Value>>(answer.body()) {
        body.insert("reason".to_owned(), json!(last_part(problem.code())));
        if let Some(token) = token {
            body.insert("token".to_owned(), json!(token.id));
        }
        *answer.body_mut() = Value::Object(body).to_string().into();
    }
    let what = HeaderValue::from_static(what);
    answer.headers_mut().insert(HEADER, what);
    answer.map(Full::new)
}

#[cfg(test)]
mod tests;
