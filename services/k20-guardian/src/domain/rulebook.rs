//! The prohibitions of K11's rulebook (K20 LLD 2, step 5). K11 has asked them already; the guardian
//! finds out on its own, with other detectors and another evaluator, what they say about a request.

mod module;

use serde::Serialize;
use serde_json::{Map, Value};

use super::action_type::Access;
use super::detect::Facts;

pub use module::{Input, Module, NoAnswer};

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
