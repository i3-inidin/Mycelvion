//! What becomes of a payment when everything is in order, and when one thing is not.

mod run;
mod unread;
mod world;

use std::sync::Arc;
use std::time::Duration;

use http::StatusCode;
use mycelvion_callctx::Call;
use mycelvion_trust::halt::Scope;
use mycelvion_wire::Timestamp;
use tokio::time::timeout;

use super::{Failure, Outcome};
use crate::domain::ports::State;
use crate::domain::sample::{Sample, TOKEN};
use run::pass;
use world::World;

/// No step, or no entry.
const NOTHING: [String; 0] = [];

/// Returns the code with which the guardian stops the payment.
async fn stopped(world: &Arc<World>) -> String {
    let outcome = pass(world, &Call::start("system.tool-call")).await;
    let Outcome::Stopped(Failure { problem, .. }) = outcome else {
        panic!("{outcome:?}")
    };
    problem.code().to_owned()
}

#[tokio::test]
async fn what_is_in_order_reaches_the_tool_once() {
    let world = World::new(|_| ());
    let mut call = Call::start("system.tool-call");
    let outcome = pass(&world, &call).await;
    let Outcome::Forwarded(answer) = outcome else {
        panic!("{outcome:?}")
    };
    assert_eq!(answer.status(), StatusCode::CREATED);
    let sent = "POST /api/v2/companies/company-01/payments in 30";
    assert_eq!(world.steps(), ["opened", "used", sent]);
    assert_eq!(world.records(), NOTHING);

    call.deadline = Some(Timestamp::now().after(Duration::from_secs(10)));
    let again = pass(&world, &call).await;
    let Outcome::Stopped(Failure { problem, token }) = again else {
        panic!("{again:?}")
    };
    assert_eq!(problem.code(), "k20.forbidden.token_invalid");
    assert_eq!(problem.evidence().unwrap().sequence, 7);
    assert_eq!(token.unwrap().id.as_str(), TOKEN);
    assert_eq!(world.records(), ["token_invalid/used of the token []"]);
    assert_eq!(world.steps()[3..], ["opened", "used"]);
}

#[tokio::test]
async fn nothing_goes_on_when_somebody_is_missing() {
    for (code, record, steps) in [
        (
            "halted.halt_state",
            "halted/halt_state of nobody knows []",
            0,
        ),
        ("halted.keys", "halted/keys of nobody knows []", 0),
        ("halted.provider", "halted/provider of the token []", 0),
        ("halted.rules", "halted/rules of the token []", 0),
        (
            "internal.unexpected",
            "internal/unexpected of the token []",
            0,
        ),
        ("unavailable.target", "", 0),
        ("halted.memory", "halted/memory of the token []", 1),
    ] {
        let world = World::new(|world| world.missing = code);
        assert_eq!(stopped(&world).await, format!("k20.{code}"));
        assert_eq!(world.records().concat(), record, "{code}");
        assert_eq!(world.steps().len(), steps, "{code}");
    }
}

#[tokio::test]
async fn new_keys_of_k19_and_k11_count_at_once() {
    let world = World::new(|world| world.outdated = world.sample.renew());
    let outcome = pass(&world, &Call::start("system.tool-call")).await;
    assert!(matches!(outcome, Outcome::Forwarded(_)), "{outcome:?}");

    // Without K18 nobody knows whether the key counts. That is a halt and no block.
    let silent = World::new(|world| {
        world.outdated = world.sample.renew();
        world.missing = "halted.keys";
    });
    assert_eq!(stopped(&silent).await, "k20.halted.keys");
    assert_eq!(silent.records(), ["halted/keys of nobody knows []"]);
    assert_eq!(silent.told(), NOTHING);
}

#[tokio::test]
async fn a_halt_covers_everything_that_the_token_names() {
    for halted in [
        (Scope::Area, "default"),
        (Scope::Agent, "a-01h2xcejqtf2nbrexx3vqjhp41"),
        (Scope::Tool, "erp-payments"),
        (Scope::ActionType, "payment.create"),
        (Scope::Token, TOKEN),
        (Scope::Key, "k19.action-token/post-quantum@1"),
    ] {
        let world = World::new(|world| world.halted = Some(halted));
        assert_eq!(stopped(&world).await, "k20.halted.halt", "{halted:?}");
        assert!(
            world.records()[0].starts_with("halted/halt of "),
            "{halted:?}"
        );
        assert!(!world.steps().contains(&"used".to_owned()), "{halted:?}");
    }
    let another = World::new(|world| world.halted = Some((Scope::Agent, "a-another")));
    let outcome = pass(&another, &Call::start("system.tool-call")).await;
    assert!(matches!(outcome, Outcome::Forwarded(_)), "{outcome:?}");
}

#[tokio::test]
async fn only_a_token_that_k11_has_consumed_counts() {
    for (state, check) in [
        (State::Open, "not_consumed"),
        (State::Revoked, "revoked"),
        (State::Expired, "expired"),
        (State::Consumed { epoch: 2 }, "epoch"),
    ] {
        let world = World::new(|world| world.state = state);
        assert_eq!(stopped(&world).await, "k20.forbidden.token_invalid");
        let record = format!("token_invalid/{check} of the token []");
        assert_eq!(world.records(), [record]);
        assert_eq!(world.steps(), NOTHING, "{check}");
    }
}

#[tokio::test]
async fn a_prohibition_stops_a_request_before_the_tool_sees_a_connection() {
    let world = World::new(|world| world.is_prohibited = true);
    assert_eq!(stopped(&world).await, "k20.forbidden.prohibited_content");
    let record = r#"prohibited_content/rules of the token ["no-iban@2"]"#;
    assert_eq!(world.records(), [record]);
    assert_eq!(world.steps(), NOTHING);
}

#[tokio::test]
async fn a_limit_that_is_reached_blocks_before_anything_is_sent() {
    let world = World::new(|world| world.is_full = true);
    assert_eq!(stopped(&world).await, "k20.forbidden.limit");
    assert_eq!(world.records(), ["limit/external_domain of the token []"]);
    assert_eq!(world.steps(), ["opened"], "nothing is sent");
}

#[tokio::test]
async fn nobody_learns_the_id_of_a_token_that_k19_has_not_signed() {
    let world = World::new(|world| world.forger = Some(Sample::new()));
    let outcome = pass(&world, &Call::start("system.tool-call")).await;
    let Outcome::Stopped(Failure { problem, token }) = outcome else {
        panic!("{outcome:?}")
    };
    assert_eq!(problem.code(), "k20.forbidden.token_invalid");
    assert_eq!(token, None);
    let record = "token_invalid/signature of nobody knows []";
    assert_eq!(world.records(), [record]);
}

#[tokio::test]
async fn others_learn_of_every_block_and_of_nothing_else() {
    let world = World::new(|world| world.is_prohibited = true);
    stopped(&world).await;
    let told = "prohibited_content of a-01h2xcejqtf2nbrexx3vqjhp41 in 7";
    assert_eq!(world.told(), [told]);

    let world = World::new(|world| world.forger = Some(Sample::new()));
    stopped(&world).await;
    assert_eq!(world.told(), ["token_invalid of nobody knows in 7"]);

    for code in ["halted.halt_state", "halted.rules", "unavailable.target"] {
        let world = World::new(|world| world.missing = code);
        stopped(&world).await;
        assert_eq!(world.told(), NOTHING, "{code} is no block");
    }
    let world = World::new(|world| {
        world.missing = "halted.evidence";
        world.is_prohibited = true;
    });
    stopped(&world).await;
    assert_eq!(world.told(), NOTHING, "nobody could cite the entry");
}

#[tokio::test]
async fn a_block_without_evidence_is_a_halt() {
    let world = World::new(|world| {
        world.missing = "halted.evidence";
        world.is_prohibited = true;
    });
    assert_eq!(stopped(&world).await, "k20.halted.evidence");
    let halted = World::new(|world| {
        world.missing = "halted.evidence";
        world.halted = Some((Scope::Tool, "erp-payments"));
    });
    assert_eq!(stopped(&halted).await, "k20.halted.halt");
    assert_eq!([world.steps(), halted.steps()], [NOTHING; 2]);
}

#[tokio::test(start_paused = true)]
async fn a_sender_without_time_gets_nothing_forwarded() {
    let world = World::new(|_| ());
    let mut call = Call::start("system.tool-call");
    call.deadline = Some(Timestamp::now().after(Duration::from_millis(900)));
    let outcome = pass(&world, &call).await;
    let Outcome::Stopped(Failure { problem, .. }) = outcome else {
        panic!("{outcome:?}")
    };
    assert_eq!(problem.code(), "k20.unavailable.deadline");
    assert_eq!(world.steps(), ["opened"]);
    assert_eq!(world.records(), NOTHING);
}

#[tokio::test(start_paused = true)]
async fn the_checks_end_with_the_time_of_the_sender() {
    for (silent, steps) in [
        ("halted.provider", vec![]),
        // The token can be used up, but the connection is closed without a request.
        ("halted.memory", vec!["opened", "used"]),
    ] {
        let world = World::new(|world| world.silent = silent);
        let mut call = Call::start("system.tool-call");
        call.deadline = Some(Timestamp::now().after(Duration::from_secs(10)));
        let outcome = timeout(Duration::from_mins(1), pass(&world, &call)).await;
        let Ok(Outcome::Stopped(Failure { problem, token })) = outcome else {
            panic!("{silent}: {outcome:?}")
        };
        assert_eq!(problem.code(), "k20.unavailable.deadline", "{silent}");
        assert_eq!(token.unwrap().id.as_str(), TOKEN, "{silent}");
        assert_eq!(world.steps(), steps, "{silent}: nothing is sent");
        assert_eq!(world.records(), NOTHING, "{silent}");
    }
}

#[tokio::test]
async fn a_halt_while_the_database_lets_the_request_wait_stops_it() {
    for (code, record) in [
        ("halted.halt", "halted/halt of the token []"),
        ("halted.halt_state", "halted/halt_state of the token []"),
    ] {
        let world = World::new(|world| world.meanwhile = Some(code));
        assert_eq!(stopped(&world).await, format!("k20.{code}"));
        assert_eq!(world.records(), [record]);
        assert_eq!(world.steps(), ["opened", "used"], "nothing is sent");
    }
}

#[tokio::test]
async fn a_request_whose_time_ends_in_the_database_is_not_sent() {
    let world = World::new(|world| world.wait = Duration::from_millis(59_500));
    let mut call = Call::start("system.tool-call");
    call.deadline = Some(Timestamp::now().after(Duration::from_mins(1)));
    let outcome = pass(&world, &call).await;
    let Outcome::Stopped(Failure { problem, .. }) = outcome else {
        panic!("{outcome:?}")
    };
    assert_eq!(problem.code(), "k20.unavailable.deadline");
    assert_eq!(world.steps(), ["opened", "used"], "nothing is sent");
}

#[tokio::test]
async fn a_token_that_ends_in_the_database_is_not_sent() {
    // It is valid for three minutes, and the clocks may differ by half a minute.
    let world = World::new(|world| world.wait = Duration::from_secs(211));
    assert_eq!(stopped(&world).await, "k20.forbidden.token_invalid");
    assert_eq!(world.records(), ["token_invalid/expired of the token []"]);
    assert_eq!(world.steps(), ["opened", "used"], "nothing is sent");
    let world = World::new(|world| world.wait = Duration::from_secs(150));
    let outcome = pass(&world, &Call::start("system.tool-call")).await;
    assert!(matches!(outcome, Outcome::Forwarded(_)), "{outcome:?}");
}

#[tokio::test]
async fn nobody_knows_what_a_tool_without_an_answer_has_done() {
    let world = World::new(|world| world.missing = "unavailable.no_answer");
    let outcome = pass(&world, &Call::start("system.tool-call")).await;
    let Outcome::Unanswered(Failure { problem, token }) = outcome else {
        panic!("{outcome:?}")
    };
    assert_eq!(problem.code(), "k20.unavailable.no_answer");
    assert_eq!(token.unwrap().id.as_str(), TOKEN);
    assert_eq!(world.steps().len(), 3, "sent once");
}
