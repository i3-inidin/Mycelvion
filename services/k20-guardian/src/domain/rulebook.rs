//! The prohibitions of K11's rulebook (K20 LLD 2.6). K11 has asked them already; the guardian finds
//! out on its own, with other detectors and another evaluator, what they say about a request.

mod document;
mod module;
#[cfg(test)]
mod tests;

use std::collections::BTreeSet;
use std::sync::Arc;

use mycelvion_jose_pq::KeySet;
use mycelvion_wire::Area;
use serde::Serialize;
use serde_json::{Map, Value};

use super::action_type::{Access, ActionType};
use super::detect::{Detector, Facts};
use super::parameters::Parameters;
use document::{Kind, Rule, Tier};

pub use document::{Document, PURPOSE, Unfit};
pub use module::{Input, Module, NoAnswer};

/// What stands for all action types.
const EVERY_ACTION: &str = "*";

/// What a prohibition is asked about (`RuleInput` in `k11.rulebook.v1`): the request alone, and
/// nothing about who wants it.
#[derive(Debug, Serialize)]
pub struct Question<'a> {
    /// The type of the action.
    pub action: &'a str,
    /// How the action changes its target.
    pub mode: Access,
    /// The target as the task plan names it.
    pub target: &'a str,
    /// The parameters as they were in the request.
    pub parameters: &'a Map<String, Value>,
    /// What the detectors have found in them.
    pub facts: &'a Facts,
}

/// An action that the prohibitions are asked about. It has copies of its own, because the rules are
/// asked on another thread.
pub struct Subject {
    /// The type of the action.
    pub action: Arc<ActionType>,
    /// The target as the task plan names it.
    pub target: String,
    /// The parameters as they were in the request.
    pub parameters: Parameters,
    /// Where the action takes place.
    pub area: Area,
}

/// The prohibitions in force, those of the product and those of every area.
pub struct Book {
    /// Sorted by their names.
    prohibitions: Vec<Prohibition>,
}

/// One prohibition in force.
struct Prohibition {
    /// The name, `<id>@<version>`.
    name: String,
    /// The only area in which it applies. Without one it applies everywhere.
    area: Option<Area>,
    action_types: BTreeSet<String>,
    /// The module, or why it can never answer.
    module: Result<Module, NoAnswer>,
}

/// What the prohibitions say about a request. When both lists are empty, nothing is prohibited.
#[derive(Debug, Default, PartialEq, Eq)]
pub struct Verdict {
    /// The names of those that speak.
    pub spoken: Vec<String>,
    /// The names of those without an answer. Each of them could have spoken.
    pub unanswered: Vec<(String, NoAnswer)>,
}

impl Book {
    /// Takes over the documents that K11 has put in force. One that does not fit makes all of them
    /// doubtful. The other types are checked as well, because the type is a part of what is signed.
    ///
    /// # Errors
    ///
    /// Returns the first thing that does not fit.
    pub fn new(documents: Vec<Document>, keys: &KeySet) -> Result<Self, Unfit> {
        let mut ids = BTreeSet::new();
        let mut has_baseline = false;
        let mut prohibitions = Vec::new();
        for document in documents {
            let Rule { name, content } = document.verified(keys)?;
            if !ids.insert(content.id) {
                return Err(Unfit::Repeated(name));
            }
            if content.kind == Kind::Prohibition {
                has_baseline |= content.tier == Tier::Baseline && content.area.is_none();
                prohibitions.push(Prohibition {
                    name,
                    area: content.area,
                    action_types: content.action_types,
                    module: Module::read(&content.rego),
                });
            }
        }
        if !has_baseline {
            return Err(Unfit::NoBaseline);
        }
        prohibitions.sort_by(|one, other| one.name.cmp(&other.name));
        Ok(Self { prohibitions })
    }

    /// Returns the names of all prohibitions.
    pub fn names(&self) -> impl Iterator<Item = &str> {
        self.prohibitions.iter().map(|rule| rule.name.as_str())
    }

    /// Returns the prohibitions that can never answer, and why.
    pub fn unreadable(&self) -> impl Iterator<Item = (&str, &NoAnswer)> {
        let all = self.prohibitions.iter();
        all.filter_map(|rule| Some((rule.name.as_str(), rule.module.as_ref().err()?)))
    }

    /// Asks every prohibition that applies to an action, with the facts that the detectors find in
    /// it.
    ///
    /// # Errors
    ///
    /// Returns [`NoAnswer`] when no rule can be asked about the action.
    pub fn ask(&self, subject: &Subject, detector: &Detector) -> Result<Verdict, NoAnswer> {
        let Subject {
            action,
            target,
            parameters,
            area,
        } = subject;
        let content = action.content(parameters);
        let content = content.map_err(|_| NoAnswer::NoQuestion)?;
        let facts = detector.facts(&content);
        let input = Input::new(&Question {
            action: &action.name,
            mode: action.mode,
            target,
            parameters: parameters.values(),
            facts: &facts,
        })?;
        let mut verdict = Verdict::default();
        for rule in &self.prohibitions {
            if !rule.applies(area, &action.name) {
                continue;
            }
            match rule.speaks(&input) {
                Ok(true) => verdict.spoken.push(rule.name.clone()),
                Ok(false) => {}
                Err(cause) => verdict.unanswered.push((rule.name.clone(), cause)),
            }
        }
        Ok(verdict)
    }
}

impl Prohibition {
    fn applies(&self, area: &Area, action: &str) -> bool {
        let is_here = self.area.as_ref().is_none_or(|own| own == area);
        is_here && (self.action_types.contains(EVERY_ACTION) || self.action_types.contains(action))
    }

    fn speaks(&self, input: &Input) -> Result<bool, NoAnswer> {
        let module = self.module.as_ref().map_err(NoAnswer::clone)?;
        module.speaks(input)
    }
}
