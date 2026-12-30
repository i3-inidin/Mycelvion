//! The parameters of an action as they were in the request, and the hashes K11 has decided about
//! (K11 LLD 2.2).

use mycelvion_wire::{Hash, Malformed, canonical};
use serde_json::{Map, Value, json};

/// The parameters of an action. The guardian takes them as they are and brings them into no other
/// form: what K11 has normalised has to arrive like that.
#[derive(Debug, Clone, PartialEq)]
pub struct Parameters {
    values: Map<String, Value>,
    text: Vec<u8>,
}

impl Parameters {
    /// Takes the parameters of a request.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] for a number that not every reader keeps.
    pub fn new(values: Map<String, Value>) -> Result<Self, Malformed> {
        let text = canonical(&values)?;
        Ok(Self { values, text })
    }

    /// Returns the values by name.
    #[must_use]
    pub fn values(&self) -> &Map<String, Value> {
        &self.values
    }

    /// Returns the canonical text (RFC 8785).
    #[must_use]
    pub fn text(&self) -> &[u8] {
        &self.text
    }

    /// Returns the hash that an action token names in `params`.
    #[must_use]
    pub fn hash(&self) -> Hash {
        Hash::sha256(&self.text)
    }

    /// Returns the hash of everything that leaves: the parameters and the contents beside them.
    ///
    /// # Errors
    ///
    /// Returns [`Malformed`] when the text cannot be written.
    pub fn content_hash(&self, bodies: &[Hash]) -> Result<Hash, Malformed> {
        let content = canonical(&json!({"params": self.values, "bodies": bodies}))?;
        Ok(Hash::sha256(&content))
    }
}

#[cfg(test)]
mod tests {
    use mycelvion_wire::Hash;
    use serde::Deserialize;
    use serde_json::{Map, Value};

    use super::Parameters;
    use crate::domain::action_type::ActionTypes;

    /// The corpus that K11 and the guardians both have to pass.
    const CORPUS: &str =
        include_str!("../../tests/corpus/generated/k11.parameter-corpus.v1.json");

    #[derive(Deserialize)]
    struct Corpus {
        content: Cases,
    }

    #[derive(Deserialize)]
    struct Cases {
        accepted: Vec<Accepted>,
        refused: Vec<Refused>,
    }

    #[derive(Deserialize)]
    struct Accepted {
        name: String,
        action: String,
        normalised: Map<String, Value>,
        params: Hash,
        #[serde(default)]
        bodies: Vec<String>,
        content_hash: Hash,
    }

    #[derive(Deserialize)]
    struct Refused {
        name: String,
        action: String,
        declared: Option<Value>,
        declared_text: Option<String>,
        member: String,
    }

    fn cases() -> Cases {
        serde_json::from_str::<Corpus>(CORPUS).unwrap().content
    }

    #[test]
    fn what_k11_has_decided_about_has_the_same_hashes_here() {
        let types = ActionTypes::new([].into()).unwrap();
        for case in cases().accepted {
            let parameters = Parameters::new(case.normalised).unwrap();
            let kind = types.find(&case.action).unwrap();
            kind.check(parameters.text()).unwrap();
            assert_eq!(parameters.hash(), case.params, "{}", case.name);
            let bodies = case.bodies.iter().map(|body| Hash::sha256(body.as_bytes()));
            let bodies: Vec<_> = bodies.collect();
            let hash = parameters.content_hash(&bodies).unwrap();
            assert_eq!(hash, case.content_hash, "{}", case.name);
        }
    }

    #[test]
    fn what_k11_refuses_does_not_pass_here_either() {
        let types = ActionTypes::new([].into()).unwrap();
        for case in cases().refused {
            // The hash finds these: it is that of other parameters than the decided ones.
            if case.member == "/from" || case.member == "/inputs" {
                continue;
            }
            let text = case.declared.map(|value| value.to_string());
            let text = text.or(case.declared_text).unwrap();
            let kind = types.find(&case.action).unwrap();
            let checked = kind.check(text.as_bytes());
            assert!(checked.is_err(), "{} was accepted", case.name);
        }
    }
}
