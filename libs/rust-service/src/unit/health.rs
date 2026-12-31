//! Health of a unit on the loopback interface: is it alive, is it ready, and which version is it.
//! Nothing here is reachable from outside the unit, so it needs no certificate.

use std::convert::Infallible;
use std::net::SocketAddr;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use bytes::Bytes;
use http::header::{CONTENT_TYPE, HOST};
use http::{HeaderValue, Request, Response, StatusCode};
use http_body_util::{BodyExt, Empty, Full, Limited};
use hyper::service::service_fn;
use hyper::{client, server};
use hyper_util::rt::{TokioIo, TokioTimer};
use mycelvion_contract::{Cause, Contract};
use serde::Serialize;
use tokio::net::{TcpListener, TcpStream};
use tokio::time::{sleep, timeout};
use tracing::warn;

use super::Failed;
use crate::Settings;

/// Where the health listener is when nothing else is set.
const LISTEN: &str = "127.0.0.1:8081";

/// The time for one health check.
const LIMIT: Duration = Duration::from_secs(3);

/// The pause after a connection that the system could not hand over.
const PAUSE: Duration = Duration::from_millis(100);

/// The longest report that is read.
const MAX_REPORT: usize = 64 << 10;

/// Returns why a condition does not hold, or `None`.
type Check = Arc<dyn Fn() -> Option<String> + Send + Sync>;

/// Knows whether a unit can do its work.
pub struct Health {
    workload: &'static str,
    version: &'static str,
    state: Mutex<State>,
}

struct State {
    is_starting: bool,
    waits_for: Option<String>,
    contracts: Vec<Provision>,
    conditions: Vec<(&'static str, Check)>,
    notices: Vec<(&'static str, Check)>,
}

/// A contract and its version.
#[derive(Clone, Serialize)]
struct Provision {
    contract: String,
    version: String,
}

/// The answer to a readiness check.
#[derive(Serialize)]
struct Report {
    component: &'static str,
    version: &'static str,
    ready: bool,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    reasons: Vec<String>,
    /// Faults that need an administrator although the unit still does its work.
    #[serde(skip_serializing_if = "Vec::is_empty")]
    notices: Vec<String>,
}

/// The answer to the question for the version.
#[derive(Serialize)]
struct Program {
    component: &'static str,
    version: &'static str,
    contracts: Vec<Provision>,
}

impl Health {
    /// Creates the health of a unit that is starting.
    pub(super) fn new(workload: &'static str, version: &'static str) -> Self {
        Self {
            workload,
            version,
            state: Mutex::new(State {
                is_starting: true,
                waits_for: None,
                contracts: Vec::new(),
                conditions: Vec::new(),
                notices: Vec::new(),
            }),
        }
    }

    fn state(&self) -> MutexGuard<'_, State> {
        self.state.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Adds a condition for readiness. The check returns why it does not hold, or `None`.
    pub fn add(
        &self,
        name: &'static str,
        check: impl Fn() -> Option<String> + Send + Sync + 'static,
    ) {
        self.state().conditions.push((name, Arc::new(check)));
    }

    /// Adds a condition that does not decide about readiness: a unit works without it, but somebody
    /// has to know.
    pub fn add_notice(
        &self,
        name: &'static str,
        check: impl Fn() -> Option<String> + Send + Sync + 'static,
    ) {
        self.state().notices.push((name, Arc::new(check)));
    }

    /// Ends the start and records what the unit provides.
    pub(super) fn started<'a>(&self, contracts: impl Iterator<Item = &'a Contract>) {
        let provision = |contract: &Contract| Provision {
            contract: contract.name().to_owned(),
            version: contract.version().to_owned(),
        };
        let mut state = self.state();
        state.is_starting = false;
        state.contracts = contracts.map(provision).collect();
    }

    /// Records the component the start is waiting for.
    pub(super) fn waits_for(&self, name: Option<&str>) {
        self.state().waits_for = name.map(str::to_owned);
    }

    /// Checks all conditions. They run without the lock, because they may take a moment.
    fn report(&self) -> Report {
        let (conditions, notices, start) = {
            let state = self.state();
            let waits_for = state.waits_for.as_deref().unwrap_or_default();
            let start = format!("starting {waits_for}").trim_end().to_owned();
            let start = state.is_starting.then_some(start);
            (state.conditions.clone(), state.notices.clone(), start)
        };
        let reasons: Vec<String> = start.into_iter().chain(failing(&conditions)).collect();
        Report {
            component: self.workload,
            version: self.version,
            ready: reasons.is_empty(),
            reasons,
            notices: failing(&notices).collect(),
        }
    }

    /// Reports whether the unit is ready, and the number of its notices.
    pub(super) fn summary(&self) -> (bool, usize) {
        let report = self.report();
        (report.ready, report.notices.len())
    }

    /// Answers `/livez`, `/readyz` and `/version`.
    fn answer(&self, path: &str) -> Response<Full<Bytes>> {
        match path {
            "/livez" => json(StatusCode::OK, &serde_json::json!({"alive": true})),
            "/readyz" => {
                let report = self.report();
                let status = if report.ready {
                    StatusCode::OK
                } else {
                    StatusCode::SERVICE_UNAVAILABLE
                };
                json(status, &report)
            }
            "/version" => {
                let program = Program {
                    component: self.workload,
                    version: self.version,
                    contracts: self.state().contracts.clone(),
                };
                json(StatusCode::OK, &program)
            }
            _ => json(
                StatusCode::NOT_FOUND,
                &serde_json::json!({"error": "not found"}),
            ),
        }
    }
}

/// Returns the reasons of all conditions that do not hold.
fn failing(conditions: &[(&'static str, Check)]) -> impl Iterator<Item = String> {
    let failed =
        |(name, check): &(&'static str, Check)| check().map(|why| format!("{name}: {why}"));
    conditions.iter().filter_map(failed)
}

fn json(status: StatusCode, value: &impl Serialize) -> Response<Full<Bytes>> {
    // Reports consist of texts and truth values, so writing one cannot fail.
    let body = serde_json::to_vec(value).unwrap_or_default();
    let mut response = Response::new(Full::from(body));
    *response.status_mut() = status;
    let content_type = HeaderValue::from_static("application/json");
    response.headers_mut().insert(CONTENT_TYPE, content_type);
    response
}

/// Opens the health listener. It accepts loopback addresses only.
pub(super) async fn open(address: Option<&str>) -> Result<TcpListener, Failed> {
    let address = address.unwrap_or(LISTEN);
    let failed = |reason: Cause| Failed::new("open health listener", reason);
    let parsed = address.parse::<SocketAddr>().ok();
    let Some(address) = parsed.filter(|address| address.ip().is_loopback()) else {
        return Err(failed("it must be on a loopback address".into()));
    };
    let opened = TcpListener::bind(address).await;
    opened.map_err(|error| failed(error.into()))
}

/// Answers health checks.
pub(super) async fn serve(listener: TcpListener, health: Arc<Health>) -> Cause {
    loop {
        let stream = match listener.accept().await {
            Ok((stream, _)) => stream,
            Err(error) => {
                warn!(error = error.to_string(), "health check not accepted");
                sleep(PAUSE).await;
                continue;
            }
        };
        let health = Arc::clone(&health);
        let service = service_fn(move |request: Request<hyper::body::Incoming>| {
            let answer = health.answer(request.uri().path());
            async { Ok::<_, Infallible>(answer) }
        });
        let connection = server::conn::http1::Builder::new()
            .timer(TokioTimer::new())
            .keep_alive(false)
            .serve_connection(TokioIo::new(stream), service);
        // The only reader is on the same machine; when it is gone there is nobody left to tell.
        tokio::spawn(timeout(LIMIT, connection));
    }
}

/// Asks the running unit whether it is ready.
pub(super) async fn probe(mut settings: Settings) -> Result<(), Cause> {
    let address = settings.optional("HEALTH_LISTEN");
    let address = address.as_deref().unwrap_or(LISTEN);
    let asked = timeout(LIMIT, ask(address)).await;
    let (status, report) = asked.map_err(|_| "no answer to the health check in time")??;
    if status == StatusCode::OK {
        return Ok(());
    }
    Err(format!("not ready: {}", String::from_utf8_lossy(&report)).into())
}

/// Gets the report of the unit behind an address.
pub(super) async fn ask(address: &str) -> Result<(StatusCode, Bytes), Cause> {
    let stream = TcpStream::connect(address).await;
    let stream = stream.map_err(|error| Failed::new("ask for health", error))?;
    let (mut sender, connection) = client::conn::http1::handshake(TokioIo::new(stream)).await?;
    tokio::spawn(connection);
    let request = Request::get("/readyz").header(HOST, address);
    let answer = sender
        .send_request(request.body(Empty::<Bytes>::new())?)
        .await?;
    let (head, body) = answer.into_parts();
    let report = Limited::new(body, MAX_REPORT).collect().await?;
    Ok((head.status, report.to_bytes()))
}
