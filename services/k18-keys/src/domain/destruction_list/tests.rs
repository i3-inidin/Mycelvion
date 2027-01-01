//! What K18 does with a version that the evidence chain calls destroyed.

use mycelvion_wire::Id;

use super::{Extent, Listed, Repeat, Returned, hash, joined};
use crate::api::RULES;
use crate::domain::destruction::{Reason, Subject};
use crate::domain::keys::reference;
use crate::domain::rules::Rules;

const RING: &str = "k12.user/p-01h2xcejqtf2nbrexx3vqjhp41";
const SIGNING_RING: &str = "k02.order/p-01h2xcejqtf2nbrexx3vqjhp41";

/// Returns what K18 does with a version that the chain calls destroyed.
fn repeat(key: &str, extent: Extent, reason: Reason) -> Option<Repeat> {
    let version = reference(key, 1).unwrap();
    let rules = Rules::parse(RULES).unwrap();
    let rule = rules.of(version.purpose()).unwrap();
    let returned = Returned {
        listed: Listed {
            certificate: Id::generate(),
            extent,
            reason,
        },
        versions: vec![version.clone()],
        is_locked: false,
    };
    returned.repeat(rule)
}

#[test]
fn a_ring_and_a_replaced_version_are_destroyed_again() {
    let ring = Repeat::Destroy(Subject::parse(RING).unwrap());
    for reason in [Reason::DataSubjectErasure, Reason::RetentionEnd] {
        assert_eq!(repeat(RING, Extent::Ring, reason), Some(ring.clone()));
    }
    for (key, reason) in [
        ("k02.access-token/post-quantum", Reason::Replacement),
        (SIGNING_RING, Reason::Compromise),
    ] {
        let version = Subject::Key(reference(key, 1).unwrap());
        let expected = Some(Repeat::Destroy(version));
        assert_eq!(repeat(key, Extent::Key, reason), expected);
    }
}

#[test]
fn a_key_that_somebody_else_may_know_is_locked_when_it_opens_data() {
    for extent in [Extent::Ring, Extent::Key] {
        let found = repeat(RING, extent, Reason::Compromise);
        assert_eq!(found, Some(Repeat::Lock));
    }
}

#[test]
fn nobody_can_have_another_key_destroyed() {
    use Reason::{Compromise, DataSubjectErasure, Replacement, RetentionEnd};
    for reason in [Compromise, DataSubjectErasure, Replacement, RetentionEnd] {
        for extent in [Extent::Ring, Extent::Key] {
            let data = repeat("k09.data/main", extent, reason);
            assert_eq!(data, None, "{extent:?} for {reason:?}");
        }
        let token = repeat("k02.access-token/post-quantum", Extent::Ring, reason);
        assert_eq!(token, None, "{reason:?}");
    }
    for reason in [Compromise, DataSubjectErasure, RetentionEnd] {
        let token = repeat("k02.access-token/post-quantum", Extent::Key, reason);
        assert_eq!(token, None, "{reason:?}");
    }
    let version = repeat(RING, Extent::Key, DataSubjectErasure);
    assert_eq!(version, None, "data ends only with its whole ring");
}

#[test]
fn one_order_destroys_all_versions_with_the_same_certificate() {
    let listed = Listed {
        certificate: Id::generate(),
        extent: Extent::Ring,
        reason: Reason::DataSubjectErasure,
    };
    let returned = |key: &str, number, is_locked| Returned {
        listed: listed.clone(),
        versions: vec![reference(key, number).unwrap()],
        is_locked,
    };
    let all = vec![
        returned(RING, 2, true),
        returned(SIGNING_RING, 1, true),
        returned(RING, 1, false),
    ];
    let joined = joined(all);
    assert_eq!(joined.len(), 2);
    let versions = [1, 2].map(|number| reference(RING, number).unwrap());
    assert_eq!(joined[0].versions, versions);
    assert!(!joined[0].is_locked && joined[1].is_locked);
}

#[test]
fn a_version_is_known_by_the_hash_of_its_reference() {
    let version = reference("k02.access-token/post-quantum", 1).unwrap();
    let expected = "sha256:585d19108d9328e252e59c862e6b1b9baf859ee34802d8be66e14c81e3d27fd6";
    assert_eq!(hash(&version).to_string(), expected);
}
