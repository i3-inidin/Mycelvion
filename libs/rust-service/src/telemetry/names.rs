//! The closed list of what may leave a unit (contract `k15.telemetry.v1`): the names of attributes,
//! and the form of their values. The collector has the same list and drops everything else (K15
//! LLD 2).

use std::borrow::Cow;
use std::collections::HashMap;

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
    /// What K15 does with the code: none, warning or page.
    Alert,
    /// The error code of the first cause in another component.
    Origin,
    /// The run a request belongs to. It stands only in steps: a measurement would get a series for
    /// every run.
    Run,
    /// The kind of a thing that is counted, in a word of the code.
    Kind,
    /// The agent behind a request, by its pseudonym.
    Agent,
    /// A tool of the registry.
    Tool,
    /// The type of an action.
    ActionType,
    /// The subject of the event transport under which an event is published.
    Subject,
    /// What has become of something, in a word of the code.
    Outcome,
}

impl Name {
    /// Returns the name in the contract.
    pub(crate) fn text(self) -> &'static str {
        match self {
            Self::Operation => "operation",
            Self::Caller => "caller",
            Self::Provider => "provider",
            Self::Code => "code",
            Self::Alert => "alert",
            Self::Origin => "origin",
            Self::Run => "run",
            Self::Kind => "kind",
            Self::Agent => "agent",
            Self::Tool => "tool",
            Self::ActionType => "action_type",
            Self::Subject => "subject",
            Self::Outcome => "outcome",
        }
    }
}

/// What is measured. In a report its name follows `mycelvion.<kNN>.`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) struct Instrument {
    pub(super) name: &'static str,
    pub(super) unit: &'static str,
    pub(super) form: Form,
    pub(super) attributes: &'static [Name],
}

/// The kind of a measurement, with its word in the contract.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
pub(super) enum Form {
    #[serde(rename = "counter")]
    Count,
    #[serde(rename = "level")]
    Level,
    #[serde(rename = "timer")]
    Time,
}

/// The place of a name that measurements may use as well as steps and logs.
const EVERYWHERE: &str = "all";

/// What the contract allows.
pub(crate) struct List {
    /// Every name with the place where it may stand.
    names: HashMap<String, String>,
    measurements: Vec<Measurement>,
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
    /// Those of all units.
    measurements: Vec<Measurement>,
    /// Those of single components, with the number of the component in their names.
    own: Vec<Measurement>,
}

#[derive(Deserialize)]
struct Entry {
    name: String,
    place: String,
}

/// What the contract says about a measurement.
#[derive(Deserialize)]
struct Measurement {
    name: String,
    form: Form,
    unit: String,
    attributes: Vec<String>,
}

impl Measurement {
    fn describes(&self, made: &Instrument) -> bool {
        let attributes = made.attributes.iter().map(|name| name.text());
        self.form == made.form && self.unit == made.unit && attributes.eq(&self.attributes)
    }
}

#[derive(Deserialize)]
struct Values {
    form: String,
    person: String,
}

impl List {
    /// Reads the generated contract. CI makes sure that it is whole.
    pub(crate) fn load() -> Result<Self, Cause> {
        let content = serde_json::from_slice::<Document>(LIST)?.content;
        // The patterns are written for RE2, in which a word consists of ASCII letters.
        let person = content.values.person.replace(r"\b", r"(?-u:\b)");
        let names = content.names.into_iter();
        let shared = content.measurements.into_iter();
        Ok(Self {
            names: names.map(|entry| (entry.name, entry.place)).collect(),
            measurements: shared.chain(content.own).collect(),
            form: Regex::new(&content.values.form)?,
            person: Regex::new(&person)?,
        })
    }

    /// Reports whether a component may measure something in this way: with names that measurements
    /// may use, and as the contract says, if it knows the measurement. Another one is the unit's
    /// own affair; no alert and no dashboard knows it.
    pub(super) fn allows(&self, component: &str, made: &Instrument) -> bool {
        let place = |name: &Name| self.names.get(name.text()).map(String::as_str);
        let mut names = made.attributes.iter();
        let are_open = names.all(|name| place(name) == Some(EVERYWHERE));
        let single = format!("{component}.{}", made.name);
        let mut known = self.measurements.iter();
        let known = known.find(|known| known.name == made.name || known.name == single);
        are_open && known.is_none_or(|known| known.describes(made))
    }

    /// Reports whether a log line may use a name.
    pub(crate) fn has(&self, name: &str) -> bool {
        self.names.contains_key(name)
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

    use super::{Form, Instrument, LIST, List, Name};
    use crate::telemetry::measure::LOST;

    #[test]
    fn every_name_has_its_place_in_the_contract() {
        let list: Value = serde_json::from_slice(LIST).unwrap();
        let names = list["content"]["names"].as_array().unwrap();
        let place = |name: Name| {
            let entry = names.iter().find(|entry| entry["name"] == name.text());
            entry.map(|entry| entry["place"].as_str().unwrap())
        };
        for name in [
            Name::Operation,
            Name::Caller,
            Name::Provider,
            Name::Code,
            Name::Alert,
            Name::Origin,
            Name::Kind,
            Name::Agent,
            Name::Tool,
            Name::ActionType,
            Name::Subject,
            Name::Outcome,
        ] {
            assert_eq!(place(name), Some("all"), "{name:?}");
        }
        assert_eq!(place(Name::Run), Some("steps"));
    }

    /// K15 has alerts and dashboards that rely on what the contract says about a measurement.
    #[test]
    fn a_measurement_is_what_the_contract_says() {
        let level = |name: &'static str, unit: &'static str, attributes: &'static [Name]| {
            let form = Form::Level;
            Instrument {
                name,
                unit,
                form,
                attributes,
            }
        };
        let list = List::load().unwrap();
        for (component, made, is_allowed) in [
            ("k05", LOST, true),
            ("k05", level(LOST.name, LOST.unit, LOST.attributes), false),
            ("k05", level("ready", "{unit}", &[]), true),
            ("k05", level("ready", "1", &[]), false),
            ("k05", level("outbox.age", "s", &[Name::Kind]), true),
            ("k05", level("outbox.age", "s", &[Name::Code]), false),
            ("k14", level("halts.age", "s", &[Name::Kind]), true),
            ("k14", level("halts.age", "ms", &[Name::Kind]), false),
            // No other component has it, so these are measurements of its own.
            ("k05", level("halts.age", "ms", &[Name::Kind]), true),
            ("k05", level("halts.age", "ms", &[Name::Run]), false),
        ] {
            let allowed = list.allows(component, &made);
            assert_eq!(allowed, is_allowed, "{component}: {made:?}");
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
