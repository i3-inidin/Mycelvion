//! The types of actions (K11 LLD 2), as far as a guardian needs them: what their parameters look
//! like, which of them hold content and which of them say whom the action reaches.

use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::sync::Arc;

use mycelvion_contract::{Contract, Fault};
use mycelvion_wire::{Malformed, canonical};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};

use super::Contradiction;
use super::detect::Content;
use super::parameters::Parameters;

/// The generated catalogue of the types that come with the product.
const PRODUCT: &[u8] = include_bytes!("generated/k11.action-types.v1.json");

/// A type as a catalogue or a package describes it.
#[derive(Debug, Clone, Deserialize)]
pub struct Description {
    /// How an action changes its target.
    pub mode: Access,
    /// The JSON Schema of the parameters.
    pub parameters: Value,
    /// The parameters with content, which the detectors read.
    #[serde(default)]
    pub content: Vec<String>,
    /// The parameters with the addresses that an action reaches. Only types of the product have
    /// them.
    #[serde(default)]
    pub recipients: Vec<String>,
    /// The parameter that names a place at the tool. Only types of the product say so.
    pub place: Option<String>,
    /// Whether this place can also be something inside the target.
    #[serde(default)]
    pub place_can_be_inside: bool,
    /// The parameters that K11 takes from something else. Only types of the product have them.
    #[serde(default)]
    pub derived: BTreeMap<String, String>,
}

/// How an action changes its target, by the word that rules use.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Access {
    /// It adds something.
    Write,
    /// It changes what is there.
    Change,
    /// It takes something away.
    Delete,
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
    /// How an action changes its target.
    pub mode: Access,
    /// The parameter that names a place at the tool, which could be another one than the target.
    pub place: Option<String>,
    /// Whether this place can also be something inside the target.
    pub place_can_be_inside: bool,
    /// The parameters that have the name of the target.
    pub named_like_target: Vec<String>,
    content: Vec<String>,
    recipients: Vec<String>,
    /// The JSON Schema of the parameters.
    form: Value,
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
        for member in description.content.iter().chain(&description.recipients) {
            if !members.properties.contains_key(member) {
                return Err(wrong(format!("there is no parameter {member}")));
            }
        }
        let mut sources = description.derived.values();
        if let Some(source) = sources.find(|source| *source != "target") {
            return Err(wrong(format!(
                "nobody can derive a parameter from {source}"
            )));
        }
        let in_path = members.in_path();
        let place = description.place;
        if let Some(name) = place.as_ref().filter(|name| !is_text(&in_path, name)) {
            return Err(wrong(format!("{name} is no text that is always there")));
        }
        Ok(Self {
            schema: contract(name, addresses, &description.parameters).map_err(wrong)?,
            in_path,
            name: name.to_owned(),
            mode: description.mode,
            place,
            place_can_be_inside: description.place_can_be_inside,
            named_like_target: description.derived.into_keys().collect(),
            content: description.content,
            recipients: description.recipients,
            form: description.parameters,
        })
    }

    /// Returns the form of a parameter that can stand in a path: one that every request has, and
    /// that is a text or a whole number.
    #[must_use]
    pub fn in_path(&self, parameter: &str) -> Option<Form> {
        self.in_path.get(parameter).copied()
    }

    /// Reports whether every request has this parameter, and as a text.
    #[must_use]
    pub fn always_has_text(&self, parameter: &str) -> bool {
        is_text(&self.in_path, parameter)
    }

    /// Checks that a parameter without references in its schema can have this value.
    ///
    /// # Errors
    ///
    /// Returns what does not match; it names the parameter, never the value.
    pub fn admits(&self, parameter: &str, value: &str) -> Result<(), String> {
        let alone = json!({"properties": {parameter: self.form["properties"][parameter]}});
        let schema = contract(&self.name, &Value::Null, &alone)?;
        let said = json!({parameter: value}).to_string();
        let checked = schema.check_document(said.as_bytes());
        checked.map_err(|fault| fault.to_string())
    }

    /// Checks the text of parameters against their schema.
    ///
    /// # Errors
    ///
    /// Returns a [`Fault`] that names the parameters that do not match, never their values.
    pub fn check(&self, parameters: &[u8]) -> Result<(), Fault> {
        self.schema.check_document(parameters)
    }

    /// Returns what the detectors search in parameters of this type (K11 LLD 3.2): their texts in
    /// the order of the type, and the addresses they name.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] for a number that not every reader keeps.
    pub fn content(&self, parameters: &Parameters) -> Result<Content, Malformed> {
        let values = parameters.values();
        let mut texts = Vec::new();
        for member in &self.content {
            if let Some(value) = values.get(member) {
                collect(value, self.form["properties"].get(member), &mut texts)?;
            }
        }
        Ok(Content {
            recipients: self.recipients(parameters),
            texts,
        })
    }

    /// Returns the addresses that an action with these parameters reaches, in lower case.
    #[must_use]
    pub fn recipients(&self, parameters: &Parameters) -> BTreeSet<String> {
        let values = parameters.values();
        let lists = self.recipients.iter();
        let lists = lists.filter_map(|member| values.get(member)?.as_array());
        let addresses = lists.flatten().filter_map(Value::as_str);
        addresses.map(str::to_ascii_lowercase).collect()
    }
}

/// Makes a contract with one document, which reads and checks parameters like everything else that
/// reaches a component.
fn contract(name: &str, addresses: &Value, parameters: &Value) -> Result<Contract, String> {
    let contract = json!({"contract": name, "version": "", "schema": "parameters", "schemas":
        {"addresses": addresses, "$defs": {"parameters": parameters}}});
    Contract::load(contract.to_string().as_bytes()).map_err(|error| error.to_string())
}

fn is_text(forms: &BTreeMap<String, Form>, parameter: &str) -> bool {
    forms.get(parameter) == Some(&Form::Text)
}

/// Collects the texts of a value in the order of its canonical form (RFC 8785). A member that the
/// schema does not describe has a name that the agent has chosen, so the name is a text, too.
fn collect(value: &Value, form: Option<&Value>, texts: &mut Vec<String>) -> Result<(), Malformed> {
    match value {
        Value::String(text) => texts.push(text.clone()),
        Value::Number(_) => {
            let number = canonical(value)?;
            texts.push(String::from_utf8_lossy(&number).into_owned());
        }
        Value::Array(items) => {
            for item in items {
                collect(item, form.and_then(|form| form.get("items")), texts)?;
            }
        }
        Value::Object(members) => {
            let mut members: Vec<_> = members.iter().collect();
            members.sort_by(|one, other| one.0.encode_utf16().cmp(other.0.encode_utf16()));
            for (name, value) in members {
                let form = form.and_then(|form| form.get("properties")?.get(name));
                if form.is_none() {
                    texts.push(name.clone());
                }
                collect(value, form, texts)?;
            }
        }
        Value::Null | Value::Bool(_) => {}
    }
    Ok(())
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

#[cfg(test)]
mod tests;
