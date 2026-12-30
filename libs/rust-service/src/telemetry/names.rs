//! The closed list of what may leave a unit (contract `k15.telemetry.v1`): the names of attributes,
//! and the form of their values. The collector has the same list and drops everything else (K15
//! LLD 2).

use std::borrow::Cow;
use std::collections::HashSet;

use mycelvion_contract::Cause;
use regex::Regex;
use serde::Deserialize;

const LIST: &[u8] = include_bytes!("../generated/k15.telemetry.v1.json");

/// The names of the contract with which units in Rust measure so far.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Name {
    /// The operation of a contract.
    Operation,
    /// The workload that sent a request.
    Caller,
    /// The workload that got a request.
    Provider,
    /// The error code, or `ok`.
    Code,
    /// The error code of the first cause in another component.
    Origin,
    /// The run a request belongs to. It stands only in steps: a measurement would get a series for
    /// every run.
    Run,
    /// The kind of a thing that is counted, in a word of the code.
    Kind,
}

impl Name {
    /// Returns the name in the contract.
    pub(crate) fn text(self) -> &'static str {
        match self {
            Self::Operation => "operation",
            Self::Caller => "caller",
            Self::Provider => "provider",
            Self::Code => "code",
            Self::Origin => "origin",
            Self::Run => "run",
            Self::Kind => "kind",
        }
    }
}

/// What the contract allows.
pub(crate) struct List {
    names: HashSet<String>,
    form: Regex,
    person: Regex,
}

#[derive(Deserialize)]
struct Document {
    content: Content,
}

#[derive(Deserialize)]
struct Content {
    names: Vec<Entry>,
    values: Values,
}

#[derive(Deserialize)]
struct Entry {
    name: String,
}

#[derive(Deserialize)]
struct Values {
    form: String,
    person: String,
}

impl List {
    /// Reads the generated contract. CI makes sure that it is whole.
    pub(crate) fn load() -> Result<Self, Cause> {
        let Content { names, values } = serde_json::from_slice::<Document>(LIST)?.content;
        // The patterns are written for RE2, in which a word consists of ASCII letters.
        let person = values.person.replace(r"\b", r"(?-u:\b)");
        Ok(Self {
            names: names.into_iter().map(|entry| entry.name).collect(),
            form: Regex::new(&values.form)?,
            person: Regex::new(&person)?,
        })
    }

    /// Reports whether a log line may use a name.
    pub(crate) fn has(&self, name: &str) -> bool {
        self.names.contains(name)
    }

    /// Reports whether a text can be the value of a measurement or a step: a name or a reference,
    /// and nobody's.
    pub(crate) fn is_value(&self, text: &str) -> bool {
        self.form.is_match(text) && !self.person.is_match(text)
    }

    /// Hides people in a text of the unit's own code, such as the cause of an error.
    pub(crate) fn cover<'a>(&self, text: &'a str) -> Cow<'a, str> {
        self.person.replace_all(text, "[person]")
    }
}

#[cfg(test)]
mod tests {
    use serde_json::Value;

    use super::{LIST, List, Name};

    #[test]
    fn every_name_has_its_place_in_the_contract() {
        let list: Value = serde_json::from_slice(LIST).unwrap();
        let names = list["content"]["names"].as_array().unwrap();
        let place = |name: Name| {
            let entry = names.iter().find(|entry| entry["name"] == name.text());
            entry.map(|entry| entry["place"].as_str().unwrap())
        };
        assert_eq!(place(Name::Run), Some("steps"));
        for name in [
            Name::Operation,
            Name::Caller,
            Name::Provider,
            Name::Code,
            Name::Origin,
            Name::Kind,
        ] {
            assert_eq!(place(name), Some("all"), "{name:?}");
        }
    }

    #[test]
    fn people_are_covered_in_every_text() {
        let list = List::load().unwrap();
        let person = "p-01hv5w7q3k8y2m4n6r9t0b1c2d";
        for (text, expected) in [
            (format!("nobody like {person}"), "nobody like [person]"),
            (
                format!("k13.person/{person}-2026-short"),
                "k13.person/[person]-2026-short",
            ),
            ("ask jo.doe@example.org".to_owned(), "ask [person]"),
            ("ask jürgen@bücher.example.".to_owned(), "ask [person]."),
            ("p-7 is nobody".to_owned(), "p-7 is nobody"),
        ] {
            assert_eq!(list.cover(&text), expected);
        }
        assert!(list.is_value("k19.action-token/post-quantum@1"));
        assert!(list.is_value(""));
        assert!(!list.is_value("What does the contract say?"));
        assert!(!list.is_value(person));
        assert!(!list.is_value(&"a".repeat(129)));
    }
}
