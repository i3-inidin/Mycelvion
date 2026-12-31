//! What is known about a request while it is answered, and the accounts for it.

use std::sync::Arc;

use mycelvion_callctx::Call;
use mycelvion_contract::Catalogue;

use super::Recorder;
use crate::telemetry::{Begin, Telemetry};

/// What is known about a request while it passes the checks. Its time runs from the beginning of
/// the visit.
#[derive(Debug)]
pub struct Visit {
    /// The name of what is asked for: an `operationId`, or a word that a host has for its requests.
    pub operation: String,
    /// The name in the caller's certificate.
    pub caller: Option<String>,
    /// The context, as soon as it was read.
    pub call: Option<Call>,
    pub(super) begin: Begin,
}

impl Visit {
    /// Begins the visit of a caller with a certificate, or of an anonymous one.
    #[must_use]
    pub fn new(operation: &str, caller: Option<&str>) -> Self {
        Self {
            operation: operation.to_owned(),
            caller: caller.map(str::to_owned),
            call: None,
            begin: Begin::now(),
        }
    }
}

/// Accounts for every request: the reason of a refusal in the evidence chain, a measurement with
/// the step of the run, and a line in the log. None of them has content.
#[derive(Clone)]
pub struct Accounts {
    pub(super) catalogue: Arc<Catalogue>,
    pub(super) recorder: Option<Arc<dyn Recorder>>,
    pub(super) telemetry: Telemetry,
}

impl Accounts {
    pub(crate) fn new(
        catalogue: Arc<Catalogue>,
        recorder: Option<Arc<dyn Recorder>>,
        telemetry: Telemetry,
    ) -> Self {
        Self {
            catalogue,
            recorder,
            telemetry,
        }
    }

    /// Measures every request from now on.
    pub(super) fn reporting_to(self, telemetry: Telemetry) -> Self {
        Self { telemetry, ..self }
    }
}
