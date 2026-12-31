//! The health of a unit on the loopback interface, with two more questions: is it alive, and which
//! version is it. Nothing here is reachable from outside the unit, so it needs no certificate.

use std::convert::Infallible;
use std::net::SocketAddr;
use std::sync::Arc;
use std::time::Duration;

use bytes::Bytes;
use http::header::{CONTENT_TYPE, HOST};
use http::{HeaderValue, Request, Response, StatusCode};
use http_body_util::{BodyExt, Empty, Full, Limited};
use hyper::body::Incoming;
use hyper::service::service_fn;
use hyper::{client, server};
use hyper_util::rt::{TokioIo, TokioTimer};
use mycelvion_contract::Cause;
use serde::Serialize;
use serde_json::json;
use tokio::net::{TcpListener, TcpStream};
use tokio::time::{sleep, timeout};
use tracing::warn;

use super::{Health, Provision};
use crate::Settings;
use crate::unit::Failed;

/// Where the health listener is when nothing else is set.
const LISTEN: &str = "127.0.0.1:8081";

/// The time for one health check.
const LIMIT: Duration = Duration::from_secs(3);

/// The pause after a connection that the system could not hand over.
const PAUSE: Duration = Duration::from_millis(100);

/// The longest report that is read.
const MAX_REPORT: usize = 64 << 10;

/// The answer to the question for the version.
#[derive(Serialize)]
struct Program {
    component: &'static str,
    version: &'static str,
    contracts: Vec<Provision>,
}

impl Health {
    /// Answers `/livez`, `/readyz` and `/version`.
    fn answer(&self, path: &str) -> Response<Full<Bytes>> {
        match path {
            "/livez" => answer(StatusCode::OK, &json!({"alive": true})),
            "/readyz" => {
                let report = self.report();
                let status = if report.state.ready {
                    StatusCode::OK
                } else {
                    StatusCode::SERVICE_UNAVAILABLE
                };
                answer(status, &report)
            }
            "/version" => {
                let program = Program {
                    component: self.workload,
                    version: self.version,
                    contracts: self.known().contracts.clone(),
                };
                answer(StatusCode::OK, &program)
            }
            _ => answer(StatusCode::NOT_FOUND, &json!({"error": "not found"})),
        }
    }
}

fn answer(status: StatusCode, value: &impl Serialize) -> Response<Full<Bytes>> {
    // Reports consist of texts and truth values, so writing one cannot fail.
    let body = serde_json::to_vec(value).unwrap_or_default();
    let mut response = Response::new(Full::from(body));
    *response.status_mut() = status;
    let content_type = HeaderValue::from_static("application/json");
    response.headers_mut().insert(CONTENT_TYPE, content_type);
    response
}

/// Opens the health listener. It accepts loopback addresses only.
pub(in crate::unit) async fn open(address: Option<&str>) -> Result<TcpListener, Failed> {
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
pub(in crate::unit) async fn serve(listener: TcpListener, health: Arc<Health>) -> Cause {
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
        let service = service_fn(move |request: Request<Incoming>| {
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
pub(in crate::unit) async fn probe(mut settings: Settings) -> Result<(), Cause> {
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
pub(in crate::unit) async fn ask(address: &str) -> Result<(StatusCode, Bytes), Cause> {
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
