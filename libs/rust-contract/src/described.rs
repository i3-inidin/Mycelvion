//! Operations as the generated file describes them (`tools/contracts/generate.py`).

use std::collections::BTreeMap;

use serde::Deserialize;

/// The names of the schemas by media type.
pub(crate) type Content = BTreeMap<String, String>;

/// An operation as the generated file describes it.
#[derive(Deserialize)]
pub(crate) struct Described {
    pub(crate) id: String,
    pub(crate) method: String,
    pub(crate) path: String,
    /// Always given, because an operation without one is open to everybody.
    pub(crate) security: Vec<Vec<String>>,
    /// The operation's own consumers, when they are not those of the contract.
    pub(crate) consumers: Option<Vec<String>>,
    #[serde(default)]
    pub(crate) parameters: Vec<Parameter>,
    pub(crate) request: Option<Body>,
    #[serde(default)]
    pub(crate) responses: BTreeMap<String, Content>,
    #[serde(default)]
    pub(crate) events: BTreeMap<String, String>,
}

/// A path, query or header parameter.
#[derive(Deserialize)]
pub(crate) struct Parameter {
    pub(crate) name: String,
    #[serde(rename = "in")]
    pub(crate) place: String,
    pub(crate) required: bool,
    pub(crate) schema: String,
}

/// The body of a request.
#[derive(Deserialize)]
pub(crate) struct Body {
    pub(crate) required: bool,
    pub(crate) content: Content,
}

impl Described {
    /// Returns the names of all schemas the operation uses.
    pub(crate) fn schemas(&self) -> impl Iterator<Item = &str> {
        let parameters = self.parameters.iter().map(|parameter| &parameter.schema);
        let request = self.request.iter().flat_map(|body| body.content.values());
        let responses = self.responses.values().flat_map(BTreeMap::values);
        let names = parameters.chain(request).chain(responses);
        names.chain(self.events.values()).map(String::as_str)
    }
}
