//! Checks of JSON texts against the schemas of a contract, and faults that name fields and never
//! their values.

use std::collections::HashMap;
use std::fmt;

use jsonschema::error::ValidationErrorKind;
use jsonschema::{Registry, ValidationError, Validator};
use mycelvion_wire::read;
use serde_json::Value;

/// The name under which the schemas of a contract refer to themselves. Nothing is ever fetched.
const DOCUMENT: &str = "https://contract.invalid/schemas.json";

/// The number of fields a fault names at most.
const MAX_FIELDS: usize = 5;

/// Says which part of a message does not match its contract. It names fields and never their
/// values, so it may go to the log and to the caller.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub struct Fault {
    place: &'static str,
    fields: Vec<String>,
}

impl Fault {
    /// Describes one thing that is wrong in a place such as `body` or `query`.
    pub(crate) fn new(place: &'static str, field: impl Into<String>) -> Self {
        Self {
            place,
            fields: vec![field.into()],
        }
    }
}

impl fmt::Display for Fault {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        let fields = self.fields.join(", ");
        write!(
            formatter,
            "{} does not match the contract: {fields}",
            self.place
        )
    }
}

/// The compiled schemas of one contract by name.
pub(crate) struct Schemas(HashMap<String, Validator>);

impl Schemas {
    /// Compiles the schemas with the given names.
    pub(crate) fn compile<'a>(
        document: Value,
        names: impl Iterator<Item = &'a str>,
    ) -> Result<Self, String> {
        let registry = Registry::new()
            .add(DOCUMENT, document)
            .and_then(jsonschema::RegistryBuilder::prepare)
            .map_err(|error| error.to_string())?;
        let options = jsonschema::options()
            .with_registry(&registry)
            .should_validate_formats(true);
        let mut compiled = HashMap::new();
        for name in names {
            if !compiled.contains_key(name) {
                let schema = options
                    .build_at(DOCUMENT, &format!("/$defs/{name}"))
                    .map_err(|error| format!("schema {name}: {error}"))?;
                compiled.insert(name.to_owned(), schema);
            }
        }
        Ok(Self(compiled))
    }

    /// Checks a JSON text. Double member names are refused first, because two readers could
    /// understand such a text differently.
    pub(crate) fn check_text(
        &self,
        place: &'static str,
        name: &str,
        text: &[u8],
    ) -> Result<(), Fault> {
        let value: Value = read(text).map_err(|_| Fault::new(place, "is not valid JSON"))?;
        self.check(place, name, &value)
    }

    /// Checks a value.
    pub(crate) fn check(
        &self,
        place: &'static str,
        name: &str,
        value: &Value,
    ) -> Result<(), Fault> {
        let Some(schema) = self.0.get(name) else {
            return Err(Fault::new(place, "has no schema"));
        };
        let mut fields = Vec::new();
        for error in schema.iter_errors(value) {
            collect(&error, &mut fields);
        }
        if fields.is_empty() {
            return Ok(());
        }
        Err(Fault { place, fields })
    }
}

/// Adds the fields of the innermost causes.
fn collect(error: &ValidationError<'_>, fields: &mut Vec<String>) {
    use ValidationErrorKind::{
        AdditionalProperties, AnyOf, OneOfNotValid, Required, UnevaluatedProperties,
    };
    if let AnyOf { context } | OneOfNotValid { context } = error.kind() {
        let causes = context.iter().flatten();
        let before = fields.len();
        causes.for_each(|cause| collect(cause, fields));
        if fields.len() > before {
            return;
        }
    }
    if fields.len() == MAX_FIELDS {
        return;
    }
    let path = error.instance_path().as_str();
    let path = if path.is_empty() { "/" } else { path };
    fields.push(match error.kind() {
        Required { property } => {
            format!("{path} lacks {}", property.as_str().unwrap_or_default())
        }
        AdditionalProperties { .. } | UnevaluatedProperties { .. } => {
            format!("{path} has unknown fields")
        }
        _ => path.to_owned(),
    });
}
