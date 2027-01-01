//! What the journal knows of the signatures that K18 has made (K18 LLD 4.7).

use mycelvion_callctx::Pending;
use mycelvion_wire::{Hash, KeyRef, Timestamp};
use serde::Deserialize;

use super::Refusal;
use super::journal::{JournalRef, Outcome, Record};
use super::rules::Operation;

/// A signature of which somebody says that K18 has made it.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Claim {
    /// The version that is said to have signed.
    pub key: KeyRef,
    /// What the journal keeps of the input.
    pub input: Hash,
    /// The SHA-256 of the signature.
    pub signature: Hash,
}

/// An entry of the journal that was found by the signatures in it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Entry {
    /// Where it is.
    pub place: JournalRef,
    /// When it was written.
    pub time: Timestamp,
    /// What it says.
    pub record: Record,
}

impl Entry {
    /// Reports whether K18 has made exactly these signatures in this one call. They are in the
    /// order of the algorithms.
    #[must_use]
    pub fn has_made(&self, claims: &[Claim]) -> bool {
        let Record {
            operation,
            result,
            keys,
            inputs,
            outputs,
            ..
        } = &self.record;
        operation == Operation::Sign.name()
            && *result == Outcome::Ok
            && claims.iter().map(|claim| &claim.key).eq(keys)
            && claims.iter().map(|claim| &claim.input).eq(inputs)
            && claims.iter().map(|claim| &claim.signature).eq(outputs)
    }
}

/// Finds signatures in the journals of all instances.
pub trait Signatures: Send + Sync {
    /// Finds the first entry of a finished call that gave exactly these results, by their hashes.
    fn find<'a>(&'a self, outputs: &'a [&'a Hash]) -> Pending<'a, Result<Option<Entry>, Refusal>>;
}

#[cfg(test)]
mod tests {
    use mycelvion_callctx::Call;
    use mycelvion_wire::{Hash, KeyRef, Timestamp};

    use super::{Claim, Entry};
    use crate::domain::journal::{JournalRef, Outcome, Record};

    fn claim(key: &str, input: &str, signature: &str) -> Claim {
        Claim {
            key: KeyRef::parse(key).unwrap(),
            input: Hash::sha256(input.as_bytes()),
            signature: Hash::sha256(signature.as_bytes()),
        }
    }

    #[test]
    fn an_entry_has_to_say_all_of_it() {
        let first = claim("k13.checkpoint/classical@1", "tree", "one");
        let second = claim("k13.checkpoint/post-quantum@1", "mu", "two");
        let claims = [first.clone(), second.clone()];
        let record = Record {
            keys: claims.iter().map(|claim| claim.key.clone()).collect(),
            inputs: claims.iter().map(|claim| claim.input.clone()).collect(),
            outputs: claims.iter().map(|claim| claim.signature.clone()).collect(),
            result: Outcome::Ok,
            ..Record::of(&Call::start("operations"), "sign")
        };
        let entry = |record: Record| Entry {
            place: JournalRef {
                instance: "k18-1".to_owned(),
                sequence: 2,
                hash: Hash::sha256(b"entry"),
            },
            time: Timestamp::now(),
            record,
        };
        let made = entry(record.clone());
        assert!(made.has_made(&claims));
        for others in [
            vec![second.clone(), first.clone()],
            vec![first.clone()],
            vec![first.clone(), first.clone()],
            vec![
                first.clone(),
                claim("k13.checkpoint/post-quantum@2", "mu", "two"),
            ],
            vec![
                first.clone(),
                claim("k13.checkpoint/post-quantum@1", "other", "two"),
            ],
            vec![],
        ] {
            assert!(!made.has_made(&others), "{others:?}");
        }
        let refused = Record {
            result: Outcome::Halted,
            ..record.clone()
        };
        assert!(!entry(refused).has_made(&claims));
        let other = Record {
            operation: "wrap".to_owned(),
            ..record
        };
        assert!(!entry(other).has_made(&claims));
    }
}
