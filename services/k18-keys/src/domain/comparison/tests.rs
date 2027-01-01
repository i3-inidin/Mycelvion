use std::time::Duration;

use mycelvion_wire::Timestamp;

use super::{Comparison, Look, Mark};
use crate::api::RULES;
use crate::domain::rules::Rules;

/// Returns a mark whose times are some minutes ago.
fn mark(until: u64, running: u64) -> Mark {
    let now = Timestamp::now();
    let ago = |minutes| now.before(Duration::from_mins(minutes));
    Mark {
        until: ago(until),
        running: ago(running),
    }
}

fn look(mark: Mark, is_fresh: bool) -> Look {
    Look {
        now: Timestamp::now(),
        mark: Some(mark),
        locks: None,
        sections: None,
        is_past: true,
        is_fresh,
    }
}

#[test]
fn before_the_comparison_only_data_and_the_chain_go_on() {
    let rules = Rules::parse(RULES).unwrap();
    let comparison = Comparison::default();
    let is_closed = |purpose| comparison.check(rules.of(purpose).unwrap()).is_err();
    for purpose in ["k02.order", "k12.user", "k13.person", "k19.action-token"] {
        assert!(is_closed(purpose), "{purpose} works");
    }
    for purpose in ["k01.edge-tls", "k02.data", "k13.checkpoint", "k18.journal"] {
        assert!(!is_closed(purpose), "{purpose} waits");
    }
    comparison.note(mark(0, 0));
    assert!(rules.iter().all(|rule| comparison.check(rule).is_ok()));
}

#[test]
fn a_database_in_use_opens_everything_and_is_not_compared() {
    let rules = Rules::parse(RULES).unwrap();
    let rule = rules.of("k12.user").unwrap();
    for is_fresh in [true, false] {
        let comparison = Comparison::default();
        comparison.assume(&look(mark(60, 1), is_fresh));
        assert_eq!(comparison.check(rule).is_ok(), is_fresh);
        assert!(!comparison.is_done());
    }
}

#[test]
fn a_mark_that_goes_back_closes_until_the_next_comparison() {
    let known = mark(5, 1);
    for seen in [Some(mark(6, 1)), Some(mark(5, 2)), None] {
        for is_done in [true, false] {
            let comparison = Comparison::default();
            if is_done {
                comparison.note(known);
            } else {
                comparison.assume(&look(known, true));
            }
            comparison.begin(Some(known));
            assert!(comparison.is_open());
            comparison.begin(seen);
            assert!(!comparison.is_open());
            comparison.assume(&look(known, true));
            comparison.go_on(known);
            assert!(!comparison.is_open(), "it opens after a restore");
            comparison.note(known);
            assert!(comparison.is_done());
        }
    }
}

#[test]
fn an_answer_that_cannot_be_used_ends_what_was_assumed() {
    let look = look(mark(5, 1), true);
    let comparison = Comparison::default();
    comparison.assume(&look);
    comparison.doubt();
    assert!(!comparison.is_open());
    comparison.assume(&look);
    assert!(!comparison.is_open(), "silence is no answer to a doubt");
    comparison.note(mark(0, 0));
    comparison.doubt();
    assert!(comparison.is_done());
}

#[test]
fn an_instance_that_goes_on_knows_the_new_mark() {
    let comparison = Comparison::default();
    comparison.note(mark(5, 5));
    let next = mark(5, 1);
    comparison.go_on(next);
    comparison.begin(Some(next));
    assert!(comparison.is_done());
    comparison.begin(Some(mark(5, 3)));
    assert!(!comparison.is_open());
}

#[test]
fn a_comparison_that_has_not_come_yet_says_nothing() {
    let mark = mark(5, 0);
    let mut look = look(mark, true);
    let hour = Duration::from_hours(1);
    assert_eq!(look.since(), Some(mark.until.before(hour)));
    look.is_past = false;
    assert_eq!(look.since(), None);
}
