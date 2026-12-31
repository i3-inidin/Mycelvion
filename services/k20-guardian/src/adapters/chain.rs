//! Entries in the evidence chain about requests that were stopped (type `h.guardian`).

use std::sync::Arc;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::Problem;
use mycelvion_trust::evidence::{Entry, Writer};
use mycelvion_wire::EvidenceRef;
use serde_json::json;

use crate::domain::ports::{Evidence, Record};

/// The form of the guardian, as entries and events name it.
pub(super) const PROTOCOL: &str = "rest";

/// Writes the entries of one guardian.
pub struct Chain {
    writer: Arc<Writer>,
    guardian: String,
}

impl Chain {
    /// Takes the name in the guardian's certificate.
    #[must_use]
    pub fn new(writer: Arc<Writer>, guardian: &str) -> Self {
        Self {
            writer,
            guardian: guardian.to_owned(),
        }
    }
}

impl Evidence for Chain {
    fn stopped<'a>(
        &'a self,
        call: &'a Call,
        record: Record<'a>,
    ) -> Pending<'a, Result<EvidenceRef, Problem>> {
        let mut fields = json!({
            "guardian": self.guardian,
            "protocol": PROTOCOL,
            "source": "k11",
            "result": "block",
            "reason": record.reason,
            "check": record.check,
        });
        if let Some(token) = record.token {
            fields["jti"] = json!(token);
        }
        if !record.rules.is_empty() {
            fields["rules"] = json!(record.rules);
        }
        let entry = Entry::new("h.guardian", fields);
        Box::pin(self.writer.write(call, entry))
    }
}
