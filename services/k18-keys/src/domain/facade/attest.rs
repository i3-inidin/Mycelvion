//! What K18 signs itself (K18 LLD 4.6 and 4.8). These signatures are not in the journal: what they
//! stand for has a row of its own in the database, which is there before the signature.

use mycelvion_jose_pq::{KeyName, SetDraft, SignatureSet};
use mycelvion_wire::Timestamp;

use super::{Facade, stopped};
use crate::domain::Refusal;
use crate::domain::admission::Target;
use crate::domain::keys::{KeyVersion, Kind, State};
use crate::domain::rules::Rule;
use crate::domain::store::Input;

/// The purpose of the keys with which K18 signs what it states itself.
pub(super) const JOURNAL: &str = "k18.journal";

impl Facade {
    /// Returns the rule of these keys.
    pub(super) fn journal_rule(&self) -> Result<&Rule, Refusal> {
        let rule = self.admission.rules().of(JOURNAL);
        rule.ok_or_else(|| Refusal::Defect(format!("no rule for {JOURNAL}").into()))
    }

    /// Signs a statement with both keys of the journal.
    pub(super) async fn attest(&self, statement: &[u8]) -> Result<SignatureSet, Refusal> {
        let rule = self.journal_rule()?;
        let target = Target::new(rule, None)?;
        let now = Timestamp::now();
        let mut keys = Vec::new();
        for kind in rule.kinds() {
            let version = self.find(rule, &target.key(kind), None).await?;
            if version.state(now) != State::Active {
                return Err(stopped(&version, now));
            }
            keys.push(version);
        }
        let [classical, post_quantum] = &keys[..] else {
            return Err(Refusal::Defect(format!("not two keys of {JOURNAL}").into()));
        };
        let draft = SetDraft::new(statement, &name(classical)?, &name(post_quantum)?);
        let draft = draft.map_err(|error| Refusal::Defect(error.into()))?;
        let input = Input::of(&draft.classical_input(), classical)?;
        let first = self.store.sign(classical, &input).await?;
        let input = Input::of(&draft.post_quantum_input(), post_quantum)?;
        let second = self.store.sign(post_quantum, &input).await?;
        Ok(draft.finish(&first, &second))
    }
}

/// Names a key as the header of its signature does.
fn name(version: &KeyVersion) -> Result<KeyName, Refusal> {
    let Kind::Signing(algorithm) = version.kind else {
        let reason = format!("{} does not sign", version.reference);
        return Err(Refusal::Defect(reason.into()));
    };
    Ok(KeyName {
        key_id: version.reference.to_string(),
        algorithm,
    })
}
