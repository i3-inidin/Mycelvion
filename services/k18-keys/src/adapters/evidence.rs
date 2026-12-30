//! The evidence chain of K13 for the domain.

use mycelvion_callctx::{Call, Pending};
use mycelvion_trust::evidence::{Entry, Writer};
use mycelvion_wire::EvidenceRef;
use serde_json::to_value;

use crate::domain::Refusal;
use crate::domain::evidence::Evidence;
use crate::domain::sections::{KIND, Section};

impl Evidence for Writer {
    fn take_over<'a>(&'a self, section: &'a Section) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        Box::pin(async move {
            let fields = to_value(&section.content);
            let fields = fields.map_err(|error| Refusal::Defect(error.into()))?;
            // K13 takes a repeat for the same entry only when its run is the same, too.
            let call = Call {
                run: section.id.clone(),
                ..Call::start("system.key-journal")
            };
            let entry = Entry::new(KIND, fields).named(section.id.as_str());
            Ok(self.write(&call, entry).await?)
        })
    }
}
