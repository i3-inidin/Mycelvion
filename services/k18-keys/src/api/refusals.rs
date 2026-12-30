//! Calls that the server refuses before the facade sees them. Their reasons are in the journal like
//! those of the facade (K18 LLD 4.3); K13 gets them with the journal.

use std::sync::Arc;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Catalogue, Problem};
use mycelvion_service::{Recorder, RefusedCall};
use mycelvion_wire::EvidenceRef;

use super::problem;
use crate::domain::journal::{Journal, Outcome, Record};

/// Writes refusals into the journal.
pub struct Refusals {
    journal: Arc<dyn Journal>,
    catalogue: Arc<Catalogue>,
}

impl Refusals {
    /// Writes into a journal and tells its failures with a catalogue.
    #[must_use]
    pub fn new(journal: Arc<dyn Journal>, catalogue: Arc<Catalogue>) -> Self {
        Self { journal, catalogue }
    }
}

impl Recorder for Refusals {
    fn refused<'a>(
        &'a self,
        call: &'a Call,
        refused: RefusedCall,
    ) -> Pending<'a, Result<Option<EvidenceRef>, Problem>> {
        let is_denied = refused.code.contains(".forbidden.");
        let reason = match refused.origin {
            Some(origin) => format!("{} because of {origin}", refused.code),
            None => refused.code,
        };
        let record = Record {
            result: if is_denied {
                Outcome::Denied
            } else {
                Outcome::Halted
            },
            reason: Some(reason),
            ..Record::of(call, &refused.operation)
        };
        Box::pin(async move {
            let written = self.journal.write(record).await;
            let written = written.map_err(|refusal| problem(&self.catalogue, refusal));
            written.map(|_| None)
        })
    }
}
