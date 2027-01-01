//! Writes entries into the evidence chain of K13 and finds them there (K13 LLD 2, 3 and 5.1;
//! contracts k13.evidence.v1 and k13.event-types.v1). An entry counts only when K13 has confirmed
//! it; without the confirmation the component halts (I-03). Nothing waits here to be written later.

mod reader;

use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Catalogue, Contract, Problem, Unusable};
use mycelvion_service::{Client, Input, Provider, Recorder, RefusedCall};
use mycelvion_wire::{EvidenceRef, Hash, Id};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

pub use reader::{Foreign, Reader, Stored};

/// The interface of K13, and the types of entries with their writers and fields.
pub(crate) const CONTRACT: &[u8] = include_bytes!("generated/k13.evidence.v1.json");
pub(crate) const TYPES: &[u8] = include_bytes!("generated/k13.event-types.v1.json");

/// How long a component waits for the confirmation (K13 LLD 3.2).
const TIMEOUT: Duration = Duration::from_secs(2);

/// Describes K13 for a client.
///
/// # Errors
///
/// Returns [`Unusable`] when the contract cannot be read.
pub fn provider(address: &str) -> Result<Provider, Unusable> {
    let provider = Provider::new("k13", address, CONTRACT)?;
    // When K13 refuses the component as such, no evidence can be written. That is a halt and not a
    // refusal of the person behind the call.
    let provider = provider.refusing_as("halted.evidence");
    Ok(provider.failing_as("halted.evidence").within(TIMEOUT))
}

/// An entry to be written. Source, run, purpose and time are set by K13.
#[derive(Debug)]
pub struct Entry {
    kind: &'static str,
    key: Option<String>,
    fields: Value,
}

impl Entry {
    /// Describes an entry with a type of the catalogue, e.g. `k18.journal.section`, and its fields
    /// as a JSON object.
    #[must_use]
    pub fn new(kind: &'static str, fields: Value) -> Self {
        Self {
            kind,
            key: None,
            fields,
        }
    }

    /// Names the entry, so that a repeat is harmless: K13 answers the same name and content with
    /// the same entry. The run and the purpose of the call count as content, and so does the
    /// version of the type, which is that of this catalogue: a later attempt in another run is
    /// refused. Without a name the entry is new every time.
    #[must_use]
    pub fn named(mut self, key: impl Into<String>) -> Self {
        self.key = Some(key.into());
        self
    }
}

/// An entry as K13 takes it.
#[derive(Serialize)]
struct NewEntry<'a> {
    #[serde(rename = "type")]
    kind: &'static str,
    version: u32,
    fields: &'a Value,
}

/// K13's confirmation of an entry.
#[derive(Deserialize)]
struct Acceptance {
    sequence: u64,
    leaf: Hash,
}

/// Writes the entries of one component.
pub struct Writer {
    workload: String,
    calls: Arc<Client>,
    catalogue: Arc<Catalogue>,
    types: Arc<Contract>,
}

impl Writer {
    /// Creates the writer of a component. The client is one for [`provider`], the catalogue the
    /// component's own.
    ///
    /// # Errors
    ///
    /// Returns [`Unusable`] when the types of entries cannot be read.
    pub fn new(workload: &str, calls: Client, catalogue: Arc<Catalogue>) -> Result<Self, Unusable> {
        Ok(Self {
            workload: workload.to_owned(),
            calls: Arc::new(calls),
            catalogue,
            types: Arc::new(Contract::load(TYPES)?),
        })
    }

    /// Returns what finds the entries of the component, over the same connection.
    #[must_use]
    pub fn reader(&self) -> Reader {
        let (calls, catalogue) = (Arc::clone(&self.calls), Arc::clone(&self.catalogue));
        Reader::new(calls, catalogue, Arc::clone(&self.types))
    }

    /// Writes an entry and returns its place in the chain after it is durable.
    ///
    /// # Errors
    ///
    /// Every error is a problem of the component's catalogue, normally `halted.evidence`, and the
    /// component must not take effect then.
    pub async fn write(&self, call: &Call, entry: Entry) -> Result<EvidenceRef, Problem> {
        let version = self.check(&entry);
        let version = version.map_err(|reason| self.catalogue.unexpected(reason))?;
        let key = entry.key.unwrap_or_else(|| Id::generate().to_string());
        let input = Input::new().named(key).json(&NewEntry {
            kind: entry.kind,
            version,
            fields: &entry.fields,
        });
        let accepted: Acceptance = self.calls.call(call, "writeEntry", input).await?;
        Ok(EvidenceRef {
            sequence: accepted.sequence,
            hash: accepted.leaf,
        })
    }

    /// Checks an entry against the catalogue and returns the version of its type. An entry that
    /// does not fit is a defect of the writing component, found here and not first in K13.
    fn check(&self, entry: &Entry) -> Result<u32, String> {
        let (workload, kind) = (&self.workload, entry.kind);
        let found = self.types.evidence_type(kind);
        let Some(found) = found.filter(|found| found.allows_writer(workload)) else {
            return Err(format!("{workload} does not write entries of type {kind}"));
        };
        let checked = found.check_fields(entry.fields.to_string().as_bytes());
        checked.map_err(|fault| format!("entry {kind}: {fault}"))?;
        Ok(found.version())
    }
}

impl Recorder for Writer {
    fn refused<'a>(
        &'a self,
        call: &'a Call,
        refused: RefusedCall,
    ) -> Pending<'a, Result<Option<EvidenceRef>, Problem>> {
        let mut fields = json!({"operation": refused.operation, "code": refused.code});
        if let Some(caller) = &call.caller {
            fields["caller"] = json!(caller);
        }
        if let Some(origin) = refused.origin {
            fields["origin"] = json!(origin);
        }
        Box::pin(async move {
            let entry = Entry::new("system.refused", fields);
            self.write(call, entry).await.map(Some)
        })
    }
}
