//! The evidence chain of K13 for the domain.

use mycelvion_callctx::{Call, Pending};
use mycelvion_trust::evidence::{Entry, Writer};
use mycelvion_wire::{EvidenceRef, Id, Timestamp};
use serde::Serialize;
use serde_json::to_value;

use crate::domain::Refusal;
use crate::domain::destruction::Destruction;
use crate::domain::evidence::Evidence;
use crate::domain::sections::{KIND, Section};

/// The type of the entry about destroyed keys.
const DESTROYED: &str = "k18.key.destroyed";

/// The entry about destroyed keys. Which they were only the certificate says.
#[derive(Serialize)]
struct Destroyed<'a> {
    certificate: &'a Id,
    grade: &'static str,
    #[serde(skip_serializing_if = "Option::is_none")]
    backup_free_from: Option<Timestamp>,
}

impl Evidence for Writer {
    fn take_over<'a>(&'a self, section: &'a Section) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        let call = Call {
            run: section.id.clone(),
            ..Call::start("system.key-journal")
        };
        Box::pin(write(self, call, &section.id, KIND, &section.content))
    }

    fn destroyed<'a>(
        &'a self,
        destruction: &'a Destruction,
    ) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        let content = &destruction.content;
        let call = Call {
            run: destruction.run.clone(),
            ..Call::start("system.key-catalogue")
        };
        let fields = Destroyed {
            certificate: &content.id,
            grade: content.grade,
            backup_free_from: content.backup_free_from,
        };
        Box::pin(write(self, call, &content.id, DESTROYED, fields))
    }
}

/// Writes an entry about something that has a name of its own. K13 takes a repeat for the same
/// entry when the name, the fields and the run of the call are the same.
async fn write(
    writer: &Writer,
    call: Call,
    name: &Id,
    kind: &'static str,
    fields: impl Serialize,
) -> Result<EvidenceRef, Refusal> {
    let fields = to_value(fields).map_err(|error| Refusal::Defect(error.into()))?;
    let entry = Entry::new(kind, fields).named(name.as_str());
    Ok(writer.write(&call, entry).await?)
}
