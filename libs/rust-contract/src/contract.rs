//! One version of an `OpenAPI` contract, or of a contract that describes events, one JSON document
//! or the types of the evidence chain.

use std::collections::HashMap;
use std::sync::Arc;

use http::Method;
use serde::Deserialize;
use serde_json::Value;

use crate::Unusable;
use crate::check::{Fault, Schemas};
use crate::described::Described;
use crate::event::{DescribedEvent, EventType};
use crate::evidence::{DescribedType, EvidenceType};
use crate::operation::Operation;

/// The generated form.
#[derive(Deserialize)]
struct Generated {
    contract: String,
    version: String,
    #[serde(default)]
    consumers: Vec<String>,
    #[serde(default)]
    operations: Vec<Described>,
    #[serde(default)]
    events: Vec<DescribedEvent>,
    /// The name of the schema when the contract describes one document, such as a token.
    schema: Option<String>,
    #[serde(default)]
    types: Vec<DescribedType>,
    /// The next versions of types, which nobody writes yet.
    #[serde(default)]
    next: Vec<DescribedType>,
    #[serde(default)]
    schemas: Value,
}

/// A contract that requests, answers and documents are checked against.
pub struct Contract {
    name: String,
    version: String,
    operations: Vec<Operation>,
    events: Vec<EventType>,
    document: Option<String>,
    types: Vec<EvidenceType>,
    next: Vec<EvidenceType>,
    schemas: Arc<Schemas>,
}

impl Contract {
    /// Reads a generated contract and compiles its schemas.
    ///
    /// # Errors
    ///
    /// Returns [`Unusable`] when the file or one of its schemas cannot be read.
    pub fn load(generated: &[u8]) -> Result<Self, Unusable> {
        let parsed: Generated = serde_json::from_slice(generated)
            .map_err(|error| Unusable(format!("contract cannot be read: {error}")))?;
        let name = parsed.contract;
        let unusable = |reason: String| Unusable(format!("contract {name}: {reason}"));
        let operations = parsed.operations.iter().flat_map(Described::schemas);
        let types = parsed.types.iter().chain(&parsed.next);
        let types = types.map(|each| each.fields.as_str());
        let events = parsed.events.iter().map(|each| each.schema.as_str());
        let names = operations.chain(parsed.schema.as_deref());
        let names = names.chain(types).chain(events);
        let schemas = Schemas::compile(parsed.schemas, names).map_err(unusable)?;
        let schemas = Arc::new(schemas);
        let connect = |described| Operation::new(described, &parsed.consumers, &schemas);
        let operations: Result<_, String> = parsed.operations.into_iter().map(connect).collect();
        let connect = |each| EvidenceType::new(each, &schemas);
        let types = parsed.types.into_iter().map(connect).collect();
        let next = parsed.next.into_iter().map(connect).collect();
        let events = parsed.events.into_iter();
        Ok(Self {
            events: events.map(|each| EventType::new(each, &schemas)).collect(),
            types,
            next,
            operations: operations.map_err(unusable)?,
            version: parsed.version,
            document: parsed.schema,
            schemas,
            name,
        })
    }

    /// Returns the name of the contract, e.g. `k13.evidence.v1`.
    #[must_use]
    pub fn name(&self) -> &str {
        &self.name
    }

    /// Returns the version of the contract, e.g. `0.4.0`.
    #[must_use]
    pub fn version(&self) -> &str {
        &self.version
    }

    /// Returns the number of the component that provides the contract, e.g. `k13`.
    #[must_use]
    pub fn component(&self) -> &str {
        self.name.split('.').next().unwrap_or_default()
    }

    /// Returns all operations in the order of the contract.
    #[must_use]
    pub fn operations(&self) -> &[Operation] {
        &self.operations
    }

    /// Returns the operation with an `operationId`.
    #[must_use]
    pub fn operation(&self, id: &str) -> Option<&Operation> {
        self.operations
            .iter()
            .find(|operation| operation.id() == id)
    }

    /// Returns the operation for a request and the values of its path parameters. The path is
    /// given as it came in, still encoded. A path with a fixed segment wins over one with a
    /// parameter in the same place.
    #[must_use]
    pub fn find(
        &self,
        method: &Method,
        path: &str,
    ) -> Option<(&Operation, HashMap<String, String>)> {
        let segments: Vec<&str> = path.split('/').collect();
        self.operations
            .iter()
            .filter(|operation| operation.method() == method)
            .filter_map(|operation| Some((operation, operation.values(&segments)?)))
            .min_by_key(|(_, values)| values.len())
    }

    /// Returns the events that the component publishes, in the order of the contract.
    #[must_use]
    pub fn event_types(&self) -> &[EventType] {
        &self.events
    }

    /// Returns the event with a name, e.g. `k18.key.locked`.
    #[must_use]
    pub fn event_type(&self, name: &str) -> Option<&EventType> {
        self.events.iter().find(|each| each.name() == name)
    }

    /// Returns the type of evidence with a name, e.g. `system.refused`, in the version that this
    /// release writes.
    #[must_use]
    pub fn evidence_type(&self, name: &str) -> Option<&EvidenceType> {
        self.types.iter().find(|each| each.name() == name)
    }

    /// Returns a version of a type of evidence: the one that this release writes, or the next one,
    /// which nobody writes yet and K13 takes already (K13 LLD 2.2).
    #[must_use]
    pub fn evidence_version(&self, name: &str, version: u32) -> Option<&EvidenceType> {
        let mut known = self.types.iter().chain(&self.next);
        known.find(|each| each.name() == name && each.version() == version)
    }

    /// Returns the highest version of a type of evidence that the contract has.
    #[must_use]
    pub fn newest_version(&self, name: &str) -> Option<&EvidenceType> {
        let known = self.types.iter().chain(&self.next);
        let known = known.filter(|each| each.name() == name);
        known.max_by_key(|each| each.version())
    }

    /// Checks a JSON text against a contract that describes one document, such as the claims of
    /// an access token.
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] when the text does not match, or when the contract describes none.
    pub fn check_document(&self, text: &[u8]) -> Result<(), Fault> {
        let Some(schema) = &self.document else {
            return Err(Fault::new("document", "is not described by the contract"));
        };
        self.schemas.check_text("document", schema, text)
    }
}
