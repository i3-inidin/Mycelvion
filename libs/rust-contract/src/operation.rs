//! The operations of a contract: which path leads to one, and who may call it.

use std::collections::{BTreeMap, HashMap};
use std::fmt::Write as _;
use std::sync::Arc;

use http::Method;

use crate::check::{Fault, Schemas};
use crate::described::{Body, Content, Described, Parameter};
use crate::percent::{decode, encode};

/// Who may call an operation (ADR-0038).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Callers {
    /// Everybody, also without a certificate.
    Anonymous,
    /// A component.
    Component,
    /// A component that shows the access token of a person or an agent.
    PersonOrAgent,
    /// A component, with or without an access token.
    ComponentOrPerson,
    /// Somebody else. Only K01 has such operations, at its outer edge.
    External,
}

impl Callers {
    /// Reads the security requirements of a contract, each a sorted list of schemes.
    fn read(security: &[Vec<String>]) -> Self {
        let (mut component, mut person) = (false, false);
        for requirement in security {
            let schemes: Vec<&str> = requirement.iter().map(String::as_str).collect();
            match schemes.as_slice() {
                ["mtls"] => component = true,
                ["accessToken", "mtls"] => person = true,
                _ => return Self::External,
            }
        }
        match (component, person) {
            (false, false) => Self::Anonymous,
            (true, false) => Self::Component,
            (false, true) => Self::PersonOrAgent,
            (true, true) => Self::ComponentOrPerson,
        }
    }

    /// Reports whether callers may or must show an access token.
    #[must_use]
    pub fn have_token(self) -> bool {
        matches!(self, Self::PersonOrAgent | Self::ComponentOrPerson)
    }
}

/// Reports whether people and systems outside the organisation reach a workload: `k01-front`,
/// `k01-voice` and the adapters `k01-voice-<family>`.
fn is_outward(workload: &str) -> bool {
    matches!(workload, "k01-front" | "k01-voice") || workload.starts_with("k01-voice-")
}

/// Reports whether a list of components names a workload. One such as `k09-connector-graph` is
/// named by itself, by its component and by its group `k09-connectors`. The name of a component never
/// means its outward units, which a list has to name themselves (interface catalogue 6).
pub(crate) fn includes(components: &[String], workload: &str) -> bool {
    let component = if is_outward(workload) {
        workload
    } else {
        workload.split('-').next().unwrap_or(workload)
    };
    components.iter().any(|named| {
        let member = named
            .strip_suffix('s')
            .and_then(|group| workload.strip_prefix(group));
        named == "all"
            || named == component
            || named == workload
            || member.is_some_and(|rest| rest.starts_with('-'))
    })
}

/// A part of a path between two slashes.
enum Segment {
    Fixed(String),
    Named(String),
}

/// One operation of an `OpenAPI` contract.
pub struct Operation {
    id: String,
    method: Method,
    callers: Callers,
    consumers: Vec<String>,
    segments: Vec<Segment>,
    pub(crate) parameters: Vec<Parameter>,
    pub(crate) request: Option<Body>,
    pub(crate) responses: BTreeMap<String, Content>,
    pub(crate) events: BTreeMap<String, String>,
    pub(crate) schemas: Arc<Schemas>,
}

impl Operation {
    /// Connects a described operation with the consumers and the schemas of its contract.
    pub(crate) fn new(
        described: Described,
        consumers: &[String],
        schemas: &Arc<Schemas>,
    ) -> Result<Self, String> {
        let method = Method::from_bytes(described.method.as_bytes())
            .map_err(|_| format!("{} has no usable method", described.id))?;
        let segment = |text: &str| match text.strip_prefix('{') {
            Some(name) => Segment::Named(name.trim_end_matches('}').to_owned()),
            None => Segment::Fixed(text.to_owned()),
        };
        Ok(Self {
            method,
            callers: Callers::read(&described.security),
            consumers: described.consumers.unwrap_or_else(|| consumers.to_vec()),
            segments: described.path.split('/').map(segment).collect(),
            parameters: described.parameters,
            request: described.request,
            responses: described.responses,
            events: described.events,
            schemas: Arc::clone(schemas),
            id: described.id,
        })
    }

    /// Returns the `operationId`.
    #[must_use]
    pub fn id(&self) -> &str {
        &self.id
    }

    /// Returns the HTTP method.
    #[must_use]
    pub fn method(&self) -> &Method {
        &self.method
    }

    /// Returns who may call the operation.
    #[must_use]
    pub fn callers(&self) -> Callers {
        self.callers
    }

    /// Reports whether a component is among the consumers.
    #[must_use]
    pub fn allows(&self, workload: &str) -> bool {
        includes(&self.consumers, workload)
    }

    /// Compares a path with that of the operation and returns the values of its parameters.
    pub(crate) fn values(&self, path: &[&str]) -> Option<HashMap<String, String>> {
        if path.len() != self.segments.len() {
            return None;
        }
        let mut values = HashMap::new();
        for (segment, given) in self.segments.iter().zip(path) {
            match segment {
                Segment::Fixed(text) if text == given => {}
                Segment::Fixed(_) => return None,
                Segment::Named(name) => {
                    let value = decode(given).filter(|value| !value.is_empty())?;
                    values.insert(name.clone(), value);
                }
            }
        }
        Some(values)
    }

    /// Returns path and query for a call.
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] when a path parameter is missing.
    pub fn address(&self, path: &[(&str, &str)], query: &[(&str, &str)]) -> Result<String, Fault> {
        let mut segments = Vec::with_capacity(self.segments.len());
        for segment in &self.segments {
            segments.push(match segment {
                Segment::Fixed(text) => text.clone(),
                Segment::Named(name) => {
                    let given = path.iter().find(|(other, _)| other == name);
                    let value = given.map(|(_, value)| encode(value));
                    value
                        .filter(|value| !value.is_empty())
                        .ok_or_else(|| Fault::new("path", format!("{name} is missing")))?
                }
            });
        }
        let mut address = segments.join("/");
        for (index, (name, value)) in query.iter().enumerate() {
            let mark = if index == 0 { '?' } else { '&' };
            // Writing to a text cannot fail.
            let _ = write!(address, "{mark}{}={}", encode(name), encode(value));
        }
        Ok(address)
    }
}
