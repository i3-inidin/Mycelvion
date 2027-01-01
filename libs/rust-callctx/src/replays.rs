//! The memory of the proofs of possession that were accepted, so that each one counts once (K02 LLD
//! 4.3).

use std::collections::{HashMap, HashSet};

use aws_lc_rs::digest::{SHA256, SHA256_OUTPUT_LEN, digest};

use crate::TokenFault;
use crate::proof::MAX_AGE;
use crate::verifier::SKEW;

/// How many seconds after it was made a proof is remembered: as long as it counts, and as long
/// again as a clock may be wrong, because a proof counts again when the clock of this component is
/// put back by that much.
const KEPT: i64 = MAX_AGE + SKEW;

/// The highest target of a unit whose callers have tokens, in calls per second: the entries of K13
/// (K13 LLD 3.1), all of them at one instance and each in a call of its own.
const CALLS_PER_SECOND: usize = 2_000;

/// How many proofs that makes, if the clocks of all callers are ahead by as much as they may be.
/// The second that has just begun counts as well.
pub(crate) const MOST: usize = CALLS_PER_SECOND * 121;

/// Remembers proofs by the second in which they were made. That second is signed, so a proof that
/// comes again is in the same group, and whole groups can go as soon as nobody can show their
/// proofs any more.
#[derive(Default)]
pub(crate) struct Replays {
    groups: HashMap<i64, HashSet<[u8; SHA256_OUTPUT_LEN]>>,
    count: usize,
    /// The first second whose proofs are still remembered.
    oldest: i64,
}

impl Replays {
    /// Remembers a proof. It refuses one that it knows, and every other one while it has no place
    /// left: a proof that is not remembered could be shown again.
    pub(crate) fn add(
        &mut self,
        proof: &str,
        issued: i64,
        now: i64,
        limit: usize,
    ) -> Result<(), TokenFault> {
        let mut id = [0; SHA256_OUTPUT_LEN];
        id.copy_from_slice(digest(&SHA256, proof.as_bytes()).as_ref());
        self.forget(now);
        let group = self.groups.get(&issued);
        if group.is_some_and(|group| group.contains(&id)) {
            return Err(TokenFault::Refused("proof was used before".to_owned()));
        }
        if self.count >= limit {
            return Err(TokenFault::Overloaded(self.count));
        }
        self.groups.entry(issued).or_default().insert(id);
        self.count += 1;
        Ok(())
    }

    /// Drops the groups that are too old, once in every second.
    fn forget(&mut self, now: i64) {
        let oldest = now.saturating_sub(KEPT);
        if oldest == self.oldest {
            return;
        }
        self.oldest = oldest;
        self.groups.retain(|second, _| *second >= oldest);
        self.count = self.groups.values().map(HashSet::len).sum();
    }
}

#[cfg(test)]
mod tests {
    use super::{CALLS_PER_SECOND, MAX_AGE, MOST, Replays, SKEW};
    use crate::TokenFault;

    const NOON: i64 = 1_798_804_800;

    /// A proof counts for 60 seconds, and its caller's clock may be ahead by 30. If the clock here
    /// is put back by 30 seconds, it counts once more.
    #[test]
    fn a_proof_is_remembered_for_as_long_as_it_can_count() {
        for issued in [NOON, NOON + SKEW] {
            let mut memory = Replays::default();
            memory.add("proof", issued, NOON, 2).unwrap();
            let end = issued + MAX_AGE + SKEW;
            for now in [NOON, issued + MAX_AGE, end, end - SKEW] {
                let repeated = memory.add("proof", issued, now, 2);
                assert!(matches!(repeated, Err(TokenFault::Refused(_))), "{now}");
            }
            memory.add("another", end + 1, end + 1, 2).unwrap();
            assert_eq!((memory.count, memory.groups.len()), (1, 1));
        }
    }

    /// The memory has to hold what K13 is built for, also when every caller's clock is ahead, and
    /// must not grow beyond.
    #[test]
    fn the_memory_is_large_enough_for_the_busiest_unit() {
        let mut memory = Replays::default();
        let (mut now, mut number) = (NOON, 0);
        while now < NOON + 200 {
            for _ in 0..CALLS_PER_SECOND {
                number += 1;
                let accepted = memory.add(&number.to_string(), now + SKEW, now, MOST);
                accepted.unwrap();
            }
            now += 1;
        }
        assert_eq!(memory.count, MOST);
        let last = now - 1;
        let more = memory.add("one more", last, last, MOST);
        assert!(matches!(more, Err(TokenFault::Overloaded(MOST))));
        let repeated = memory.add(&number.to_string(), last + SKEW, last, MOST);
        assert!(matches!(repeated, Err(TokenFault::Refused(_))));
        memory.add("one more", now, now, MOST).unwrap();
    }
}
