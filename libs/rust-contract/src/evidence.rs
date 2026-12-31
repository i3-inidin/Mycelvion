//! Types of the evidence chain (contract k13.event-types.v1): who writes an entry and which fields
//! it has. Writers check an entry with them before they send it, K13 before it accepts it.

use std::sync::Arc;

use serde::Deserialize;

use crate::check::{Fault, Schemas};
use crate::operation::includes;

/// A type as the generated file describes it. Its personal fields are not read, because no Rust
/// component writes any.
#[derive(Deserialize)]
pub(crate) struct DescribedType {
    #[serde(rename = "type")]
    name: String,
    version: u32,
    writers: Vec<String>,
    /// Whether the writers are names of units, and no other unit of a component is meant.
    exact: bool,
    /// The name of the schema.
    pub(crate) fields: String,
}

/// One type of entry in the evidence chain.
pub struct EvidenceType {
    described: DescribedType,
    schemas: Arc<Schemas>,
}

impl EvidenceType {
    /// Connects a described type with the schemas of its contract.
    pub(crate) fn new(described: DescribedType, schemas: &Arc<Schemas>) -> Self {
        Self {
            described,
            schemas: Arc::clone(schemas),
        }
    }

    /// Returns the name, e.g. `system.refused`.
    #[must_use]
    pub fn name(&self) -> &str {
        &self.described.name
    }

    /// Returns the version of the fields.
    #[must_use]
    pub fn version(&self) -> u32 {
        self.described.version
    }

    /// Reports whether the writers are names of units, because somebody acts upon the entries.
    #[must_use]
    pub fn exact(&self) -> bool {
        self.described.exact
    }

    /// Reports whether a workload may write entries of the type. The name of a component stands for
    /// all of its units, unless the type is exact.
    #[must_use]
    pub fn allows_writer(&self, workload: &str) -> bool {
        let writers = &self.described.writers;
        if self.described.exact {
            return writers.iter().any(|writer| writer == workload);
        }
        includes(writers, workload)
    }

    /// Checks the fields of an entry, given as a JSON object.
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] when they are not those of the type.
    pub fn check_fields(&self, text: &[u8]) -> Result<(), Fault> {
        let schema = &self.described.fields;
        self.schemas.check_text("fields", schema, text)
    }
}
