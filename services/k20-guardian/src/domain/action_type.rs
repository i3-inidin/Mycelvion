//! The types of actions (K11 LLD 2), as far as a guardian needs them: what their parameters look
//! like and which of them hold content.

use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::sync::Arc;

use mycelvion_contract::{Contract, Fault};
use serde::Deserialize;
use serde_json::{Value, json};

use super::Contradiction;

/// The generated catalogue of the types that come with the product.
const PRODUCT: &[u8] = include_bytes!("generated/k11.action-types.v1.json");

/// A type as a catalogue or a package describes it.
#[derive(Debug, Clone, Deserialize)]
pub struct Description {
    /// The JSON Schema of the parameters.
    pub parameters: Value,
    /// The parameters with content, which the detectors read.
    #[serde(default)]
    pub content: Vec<String>,
}

/// The form of a parameter, as far as a path has to know it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Form {
    /// A text.
    Text,
    /// A whole number.
    Whole,
}

/// One type of action.
pub struct ActionType {
    /// The name in task plans, action tokens and receipts.
    pub name: String,
    /// The parameters with content, which the detectors read.
    pub content: Vec<String>,
    /// The parameters that every request has and whose value one segment of a path can hold.
    in_path: BTreeMap<String, Form>,
    schema: Contract,
}

/// The part of a schema that says which members there are.
#[derive(Deserialize)]
struct Members {
    properties: BTreeMap<String, Value>,
    #[serde(default)]
    required: BTreeSet<String>,
}

impl ActionType {
    fn new(name: &str, description: Description, addresses: &Value) -> Result<Self, Contradiction> {
        let wrong = |reason: String| Contradiction(format!("action type {name}: {reason}"));
        let members = Members::deserialize(&description.parameters);
        let members = members.map_err(|error| wrong(error.to_string()))?;
        for member in &description.content {
            if !members.properties.contains_key(member) {
                return Err(wrong(format!("there is no parameter {member}")));
            }
        }
        // A contract with one document reads and checks parameters like everything else that reaches
        // a component.
        let contract = json!({"contract": name, "version": "", "schema": "parameters", "schemas":
            {"addresses": addresses, "$defs": {"parameters": description.parameters}}});
        let schema = Contract::load(contract.to_string().as_bytes());
        Ok(Self {
            schema: schema.map_err(|error| wrong(error.to_string()))?,
            in_path: members.in_path(),
            name: name.to_owned(),
            content: description.content,
        })
    }

    /// Returns the form of a parameter that can stand in a path: one that every request has, and
    /// that is a text or a whole number.
    #[must_use]
    pub fn in_path(&self, parameter: &str) -> Option<Form> {
        self.in_path.get(parameter).copied()
    }

    /// Checks the text of parameters against their schema.
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] that names the parameters that do not match, never their values.
    pub fn check(&self, parameters: &[u8]) -> Result<(), Fault> {
        self.schema.check_document(parameters)
    }
}

impl Members {
    fn in_path(&self) -> BTreeMap<String, Form> {
        let form = |schema: &Value| match schema["type"].as_str() {
            Some("string") => Some(Form::Text),
            Some("integer") => Some(Form::Whole),
            _ => None,
        };
        let required = self.properties.iter();
        let required = required.filter(|(name, _)| self.required.contains(*name));
        let fitting = required.filter_map(|(name, schema)| Some((name.clone(), form(schema)?)));
        fitting.collect()
    }
}

/// The action types a guardian knows.
pub struct ActionTypes(HashMap<String, Arc<ActionType>>);

/// The catalogue of the product in its generated form.
#[derive(Deserialize)]
struct Generated {
    content: Catalogue,
}

#[derive(Deserialize)]
struct Catalogue {
    /// The form of an address, to which the types refer.
    addresses: Value,
    types: BTreeMap<String, Description>,
}

impl ActionTypes {
    /// Puts the types of the product and those from packages together. A package cannot describe a
    /// type in a name space of the product (K11 LLD 2.3).
    ///
    /// # Errors
    ///
    /// Returns [`Contradiction`] when a type cannot be used.
    pub fn new(packages: BTreeMap<String, Description>) -> Result<Self, Contradiction> {
        let product: Generated = serde_json::from_slice(PRODUCT)
            .map_err(|error| Contradiction(format!("the action types of the product: {error}")))?;
        let Catalogue { addresses, types } = product.content;
        let reserved: BTreeSet<_> = types.keys().map(|name| space(name).to_owned()).collect();
        if let Some(name) = packages.keys().find(|name| reserved.contains(space(name))) {
            let reason = "is in a name space of the product";
            return Err(Contradiction(format!("action type {name} {reason}")));
        }
        let all = types.into_iter().chain(packages);
        let known = all.map(|(name, description)| {
            let built = ActionType::new(&name, description, &addresses)?;
            Ok((name, Arc::new(built)))
        });
        Ok(Self(known.collect::<Result<_, Contradiction>>()?))
    }

    /// Returns a type by its name.
    #[must_use]
    pub fn find(&self, name: &str) -> Option<&Arc<ActionType>> {
        self.0.get(name)
    }
}

/// Returns the part of a name before the dot.
fn space(name: &str) -> &str {
    name.split('.').next().unwrap_or(name)
}
