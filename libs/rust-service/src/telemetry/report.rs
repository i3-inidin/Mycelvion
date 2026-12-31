//! Sending: everything that was collected goes to the collector again and again. Telemetry is not
//! evidence (K15 HLD 3): when nobody takes it, the unit goes on, and its health report says so.

use std::time::Duration;

use http::header::CONTENT_TYPE;
use http::{Request, StatusCode};
use http_body_util::{BodyExt, Full, Limited};
use mycelvion_callctx::Pending;
use mycelvion_identity::{Refusal, Transport};
use serde::Deserialize;
use serde_json::Value;
use tokio::time::{Instant, MissedTickBehavior, interval_at, timeout};
use tokio_util::sync::CancellationToken;

use super::otlp::Kind;
use super::{BATCH, Reporter, Telemetry};

/// The time a unit that ends takes to send the rest.
const LAST: Duration = Duration::from_secs(3);

/// The time for one message.
const ANSWER: Duration = Duration::from_secs(10);

/// What is read of the collector's answer.
const MAX_ANSWER: usize = 64 << 10;

/// Why a message did not arrive.
#[derive(Debug, thiserror::Error)]
pub(crate) enum Undelivered {
    /// The collector cannot take it now. It is sent again.
    #[error("the collector does not answer: {0}")]
    Away(String),
    /// The collector does not accept it, and would not do so a second time.
    #[error("the collector refuses the message: {0}")]
    Refused(String),
}

/// Takes messages. The path is that of OTLP over HTTP, e.g. `/v1/metrics`.
pub(crate) trait Destination: Send + Sync {
    /// Delivers one message.
    fn send(&self, path: &'static str, message: Vec<u8>) -> Pending<'_, Result<(), Undelivered>>;
}

/// The collector of the installation.
pub(crate) struct Collector {
    /// An https address without a path.
    pub(crate) address: String,
    pub(crate) transport: Transport,
}

impl Destination for Collector {
    fn send(&self, path: &'static str, message: Vec<u8>) -> Pending<'_, Result<(), Undelivered>> {
        Box::pin(async move {
            let answer = timeout(ANSWER, self.exchange(path, message)).await;
            answer.unwrap_or_else(|_| Err(Undelivered::Away("no answer in time".to_owned())))
        })
    }
}

impl Collector {
    async fn exchange(&self, path: &str, message: Vec<u8>) -> Result<(), Undelivered> {
        let request = Request::post(format!("{}{path}", self.address))
            .header(CONTENT_TYPE, "application/json")
            .body(Full::from(message))
            .map_err(|error| Undelivered::Refused(error.to_string()))?;
        let answer = self.transport.request(request).await;
        let answer =
            answer.map_err(|error| Undelivered::Away(Refusal::behind(&error).to_string()))?;
        let status = answer.status();
        let body = Limited::new(answer.into_body(), MAX_ANSWER).collect().await;
        let body = body.map_err(|error| Undelivered::Away(error.to_string()))?;
        judge(status, &body.to_bytes())
    }
}

/// Says whether an answer means that the message has arrived.
fn judge(status: StatusCode, content: &[u8]) -> Result<(), Undelivered> {
    #[derive(Deserialize)]
    struct Answer {
        #[serde(default, rename = "partialSuccess")]
        partly: Partly,
    }
    #[derive(Default, Deserialize)]
    struct Partly {
        #[serde(default, rename = "errorMessage")]
        reason: String,
    }
    if status == StatusCode::TOO_MANY_REQUESTS || status.is_server_error() {
        return Err(Undelivered::Away(format!("status {status}")));
    }
    if status != StatusCode::OK {
        return Err(Undelivered::Refused(format!("status {status}")));
    }
    let answer: Answer = serde_json::from_slice(content)
        .map_err(|error| Undelivered::Away(format!("its answer is not of OTLP: {error}")))?;
    if answer.partly.reason.is_empty() {
        return Ok(());
    }
    Err(Undelivered::Refused(answer.partly.reason))
}

impl Telemetry {
    /// Sends what was collected until the token is cancelled, and then the rest. The pause is the
    /// longest time between two reports.
    pub(crate) async fn run(self, to: impl Destination, pause: Duration, end: CancellationToken) {
        let Some(reporter) = &self.0 else { return };
        let mut ticks = interval_at(Instant::now() + pause, pause);
        ticks.set_missed_tick_behavior(MissedTickBehavior::Delay);
        while !end.is_cancelled() {
            tokio::select! {
                () = end.cancelled() => break,
                _ = ticks.tick() => {}
                () = reporter.wake.notified() => {}
            }
            end.run_until_cancelled(reporter.deliver(&to)).await;
        }
        // Whether the last report arrives in time concerns nobody: there is no unit left to say so.
        let _ = timeout(LAST, reporter.deliver(&to)).await;
        reporter.state().before.clear();
    }
}

impl Reporter {
    /// Sends one report: all measurements, and the steps and lines that wait.
    async fn deliver(&self, to: &impl Destination) {
        let before = self.state().before.clone();
        for set in &before {
            set();
        }
        let kind = Kind::Measurement;
        let message = kind.message(&self.source, &self.measurements());
        let sent = [
            to.send(kind.path(), message).await,
            self.empty(Kind::Step, to).await,
            self.empty(Kind::Line, to).await,
        ];
        let failures = sent.into_iter().filter_map(Result::err);
        let failures: Vec<String> = failures.map(|failure| failure.to_string()).collect();
        self.state().failure = (!failures.is_empty()).then(|| failures.join("; "));
    }

    /// Returns the numbers of everything that was measured.
    fn measurements(&self) -> Vec<Value> {
        let state = self.state();
        let measured = state.measured.values();
        let entries = measured.filter_map(|each| each.entry(&self.prefix, self.started));
        entries.collect()
    }

    /// Sends what waits in messages of limited size. One that did not arrive stays for the next
    /// report; one that the collector refuses is lost.
    async fn empty(&self, kind: Kind, to: &impl Destination) -> Result<(), Undelivered> {
        loop {
            let batch: Vec<Value> = {
                let mut state = self.state();
                state.waiting(kind).iter().take(BATCH).cloned().collect()
            };
            if batch.is_empty() {
                return Ok(());
            }
            let count = batch.len();
            let message = kind.message(&self.source, &batch);
            let sent = to.send(kind.path(), message).await;
            if matches!(sent, Err(Undelivered::Away(_))) {
                return sent;
            }
            let mut state = self.state();
            state.waiting(kind).drain(..count);
            if sent.is_err() {
                state.lose(kind, count);
                return sent;
            }
        }
    }
}
