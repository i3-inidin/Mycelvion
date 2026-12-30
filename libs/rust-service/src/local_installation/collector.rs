//! Stand-in for the collector of K15: it keeps what the units report, so that a test sees what
//! leaves a unit and what does not.

use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use http::{Request, Response};
use http_body_util::BodyExt;
use hyper::body::Incoming;
use mycelvion_callctx::Pending;
use mycelvion_contract::Cause;
use mycelvion_identity::Name;
use tokio::time::sleep;

use super::{Installation, Script};

/// How often a test looks for a report, and the time between two looks.
const LOOKS: u32 = 400;
const PAUSE: Duration = Duration::from_millis(50);

/// Who has reported, and what.
type Reports = Arc<Mutex<Vec<(String, String)>>>;

/// Takes measurements, steps and log lines.
pub struct Collector {
    address: String,
    reports: Reports,
}

impl Installation {
    /// Starts a collector.
    ///
    /// # Errors
    ///
    /// Returns why it cannot listen.
    pub async fn collect(&self) -> Result<Collector, Cause> {
        let reports = Reports::default();
        let kept = Arc::clone(&reports);
        let answer = move |caller: Option<&Name>, request: Request<Incoming>| {
            let caller = caller.map(|name| name.component().to_owned());
            let answer = keep(Arc::clone(&kept), caller.unwrap_or_default(), request);
            let answer: Pending<'static, _> = Box::pin(answer);
            answer
        };
        Ok(Collector {
            address: self.perform("k15-collector", Arc::new(answer)).await?,
            reports,
        })
    }
}

/// Keeps a report and answers as OTLP over HTTP asks for.
async fn keep(reports: Reports, caller: String, request: Request<Incoming>) -> Response<Script> {
    // A report that breaks off is none; the unit sends it again.
    if let Ok(report) = request.into_body().collect().await {
        let report = String::from_utf8_lossy(&report.to_bytes()).into_owned();
        lock(&reports).push((caller, report));
    }
    Response::new(Script::of("{}"))
}

fn lock(reports: &Reports) -> MutexGuard<'_, Vec<(String, String)>> {
    reports.lock().unwrap_or_else(PoisonError::into_inner)
}

impl Collector {
    /// Returns the address for the setting `K15_COLLECTOR_ADDRESS`.
    #[must_use]
    pub fn address(&self) -> &str {
        &self.address
    }

    /// Returns everything a unit has reported so far, in the JSON form of OTLP.
    #[must_use]
    pub fn reported(&self, unit: &str) -> String {
        let reports = lock(&self.reports);
        let reports = reports.iter().filter(|(caller, _)| caller == unit);
        reports.map(|(_, report)| report.as_str()).collect()
    }

    /// Waits until a unit has reported every part, such as the name of a measurement. Returns what
    /// is still missing after some time.
    pub async fn missing<'a>(&self, unit: &str, parts: &[&'a str]) -> Vec<&'a str> {
        let mut missing = parts.to_vec();
        for _ in 0..LOOKS {
            let reported = self.reported(unit);
            missing.retain(|part| !reported.contains(part));
            if missing.is_empty() {
                break;
            }
            sleep(PAUSE).await;
        }
        missing
    }
}
