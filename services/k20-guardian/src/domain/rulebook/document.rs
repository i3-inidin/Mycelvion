//! A rule document as K11 gives it out (K11 LLD 3.2). Nothing in it counts before the hash fits the
//! content and both signatures of K11 fit the hash.

use std::collections::BTreeSet;

use mycelvion_jose_pq::{KeySet, Refusal, SignatureSet};
use mycelvion_wire::{Area, Hash, canonical};
use serde::Deserialize;
use serde_json::{Map, Value, json};

/// The purpose of the keys with which K11 signs rule documents.
pub const PURPOSE: &str = "k11.rule-document";

/// The state of a document whose rule is in force.
const ACTIVE: &str = "active";
/// The member of a content that is not signed. K11 leaves it out of a list.
const TESTS: &str = "tests";

/// A version of a rule document that nobody has checked yet.
#[derive(Debug, Deserialize)]
pub struct Document {
    content: Map<String, Value>,
    version: u32,
    state: String,
    hash: Hash,
    signature: Option<SignatureSet>,
}

/// A rule that K11 has put in force.
#[derive(Debug, PartialEq, Eq)]
pub struct Rule {
    /// The name in decisions and evidence, `<id>@<version>`.
    pub name: String,
    /// What it says.
    pub content: Content,
}

/// What a rule document says, as far as the guardian needs it.
#[derive(Debug, PartialEq, Eq, Deserialize)]
pub struct Content {
    /// The name of the document in all its versions.
    pub id: String,
    /// The only area in which the rule applies. Without one it applies everywhere.
    pub area: Option<Area>,
    /// Whose rule it is.
    pub tier: Tier,
    /// What the rule can do.
    #[serde(rename = "type")]
    pub kind: Kind,
    /// The action types it is about.
    pub action_types: BTreeSet<String>,
    /// The module.
    pub rego: String,
}

/// Whose rule it is.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Tier {
    /// One of the product that nothing relaxes.
    Baseline,
    /// Another one of the product, or one of an area.
    Default,
    /// One that relaxes another one.
    Exception,
}

/// What a rule can do.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Kind {
    /// It denies and looks at nothing but the action, so that a guardian can ask it, too.
    Prohibition,
    /// It denies and looks at everything.
    Condition,
    /// It asks for a person.
    Referral,
    /// It relaxes another rule.
    Exception,
}

/// Why the rule documents of K11 are not taken over. The text is for administrators.
#[derive(Debug, PartialEq, Eq, thiserror::Error)]
pub enum Unfit {
    /// Something is not as the contract says.
    #[error("a rule document does not have the form of its contract")]
    Form,
    /// A document whose rule nobody has to follow.
    #[error("{0} is not in force")]
    NotInForce(String),
    /// The hash is not that of the content.
    #[error("{0} has another content than its hash says")]
    Content(String),
    /// K11 has not signed the hash.
    #[error("{0} is not signed by K11: {1}")]
    Signature(String, Refusal),
    /// Two versions of a document at once.
    #[error("{0} is in force more than once")]
    Repeated(String),
    /// The product always has a prohibition, so the list is not complete.
    #[error("the prohibitions of the product are missing")]
    NoBaseline,
}

impl Document {
    /// Returns the rule if K11 has put exactly this version in force.
    ///
    /// # Errors
    ///
    /// Returns what does not fit.
    pub fn verified(self, keys: &KeySet) -> Result<Rule, Unfit> {
        let Self {
            mut content,
            version,
            state,
            hash,
            signature,
        } = self;
        content.remove(TESTS);
        let text = canonical(&content).map_err(|_| Unfit::Form)?;
        let content = serde_json::from_value(Value::Object(content));
        let content: Content = content.map_err(|_| Unfit::Form)?;
        let name = format!("{}@{version}", content.id);
        if state != ACTIVE {
            return Err(Unfit::NotInForce(name));
        }
        if Hash::sha256(&text) != hash {
            return Err(Unfit::Content(name));
        }
        let area = content.area.as_ref().map_or("", Area::as_str);
        let signed = json!({"area": area, "hash": hash, "id": content.id, "version": version});
        let signed = canonical(&signed).map_err(|_| Unfit::Form)?;
        let checked = signature.ok_or(Refusal::Unexpected("no signature"));
        let checked = checked.and_then(|signature| {
            signature.verify(Some(&signed), |header| {
                keys.find_for(PURPOSE, header.key_id.as_deref()?).cloned()
            })
        });
        match checked {
            Ok(_) => Ok(Rule { name, content }),
            Err(refusal) => Err(Unfit::Signature(name, refusal)),
        }
    }
}
