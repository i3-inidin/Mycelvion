//! Which call a halt covers, and the age of the state (K14 LLD 2 and 3.1).

use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::Call;
use mycelvion_service::Gate;
use mycelvion_service::local_installation::{Installation, catalogue};
use mycelvion_wire::Id;
use serde_json::json;
use tokio::time::{advance, pause};

use super::{Effect, Follower, Halt, Phase, Scope, State, Use, provider};

const PERSON: &str = "p-01h2xcejqtf2nbrexx3vqjhp41";
const AGENT: &str = "a-01h2xcejqtf2nbrexx3vqjhp41";
const TOKEN: &str = "0198c5a0-0000-7000-8000-000000000001";
const RUN: &str = "0198c5a0-0000-7000-8000-000000000002";
const OTHER: &str = "0198c5a0-0000-7000-8000-000000000003";

/// Returns the call of an agent for a person, through a component as intermediary.
fn agent_call() -> Call {
    let token = json!({
        "iss": "https://k02.test", "aud": "k09", "cnf": {"jkt": "x"}, "sub": PERSON,
        "act": {"sub": "s-k05", "act": {"sub": AGENT}}, "area": "finance", "iat": 0, "exp": 300,
        "jti": TOKEN});
    Call {
        run: Id::parse(RUN).unwrap(),
        token: Some(Arc::new(serde_json::from_value(token).unwrap())),
        ..Call::start("operations")
    }
}

/// Returns a halt that stops everything it covers.
fn halt(scope: Scope, target: &str) -> Halt {
    Halt {
        id: Id::parse(OTHER).unwrap(),
        scope,
        target: (!target.is_empty()).then(|| target.to_owned()),
        effect: Effect::Stop,
        state: Phase::Active,
    }
}

#[test]
fn a_halt_covers_what_it_names() {
    let system = Call::start("operations");
    let mail = [Use {
        scope: Scope::Tool,
        target: "mail",
    }];
    for (scope, target, covers_agent, covers_system) in [
        (Scope::Installation, "", true, true),
        (Scope::System, "crm", true, true),
        (Scope::Area, "finance", true, false),
        (Scope::Area, "sales", false, false),
        (Scope::Agent, AGENT, true, false),
        (Scope::Agent, PERSON, false, false),
        (Scope::Token, TOKEN, true, false),
        (Scope::Token, OTHER, false, false),
        (Scope::Task, RUN, true, false),
        (Scope::Tool, "mail", true, true),
        (Scope::Tool, "calendar", false, false),
        (Scope::ActionType, "mail", false, false),
        (Scope::Key, "k09.data/main@1", false, false),
    ] {
        let halt = halt(scope, target);
        let covered = [&agent_call(), &system].map(|call| halt.covers(call, &mail));
        assert_eq!(covered, [covers_agent, covers_system], "{halt}, {target}");
    }
}

#[test]
fn the_effect_depends_on_the_phase() {
    for (effect, state, stops_reading) in [
        (Effect::Stop, Phase::Active, true),
        (Effect::ReadOnly, Phase::Active, false),
        (Effect::Stop, Phase::Observation, false),
        (Effect::ReadOnly, Phase::Observation, false),
    ] {
        let halt = Halt {
            effect,
            state,
            ..halt(Scope::Installation, "")
        };
        assert_eq!(halt.applies(false), stops_reading, "{effect:?} {state:?}");
        assert!(halt.applies(true), "{effect:?} {state:?}");
    }
}

/// Returns a follower that has asked nobody yet. From now on the clock moves only when the test
/// says so.
async fn follower() -> Follower {
    let installation = Installation::new().unwrap();
    let provider = provider("https://k14.test").unwrap();
    let calls = installation.client("k09", provider).await.unwrap();
    pause();
    Follower::new(calls, catalogue("k09").unwrap(), false)
}

fn state(version: i64, halts: Vec<Halt>) -> State {
    State { version, halts }
}

/// Returns the code that the agent's call gets, or nothing when it may go on.
fn code(follower: &Follower) -> String {
    let checked = follower.check(&agent_call());
    checked.map_or_else(|problem| problem.code().to_owned(), |()| String::new())
}

#[tokio::test]
async fn an_old_state_halts_everything() {
    let follower = follower().await;
    assert_eq!(code(&follower), "k09.halted.halt_state");
    let early = follower.confirm(1);
    assert!(early.is_err(), "a keep-alive replaces the first state");
    follower.accept(state(4, Vec::new())).unwrap();
    assert_eq!(code(&follower), "");
    advance(Duration::from_secs(29)).await;
    assert_eq!(code(&follower), "");
    advance(Duration::from_secs(1)).await;
    assert_eq!(code(&follower), "k09.halted.halt_state");
    follower.confirm(4).unwrap();
    assert_eq!(code(&follower), "");
}

#[tokio::test]
async fn what_is_halted_stays_halted_without_a_current_state() {
    let follower = follower().await;
    assert_eq!(follower.halted(Scope::Key), [""; 0]);
    let released = Halt {
        state: Phase::Observation,
        ..halt(Scope::Key, "k09.data/main@2")
    };
    let halts = vec![
        halt(Scope::Key, "k09.data/main@1"),
        halt(Scope::Agent, AGENT),
        released,
    ];
    follower.accept(state(4, halts)).unwrap();
    advance(Duration::from_hours(1)).await;
    assert!(follower.outdated().is_some());
    assert_eq!(follower.halted(Scope::Key), ["k09.data/main@1"]);
}

#[tokio::test]
async fn a_node_that_lags_behind_confirms_nothing() {
    let follower = follower().await;
    let halts = vec![halt(Scope::Agent, AGENT)];
    follower.accept(state(4, halts)).unwrap();
    advance(Duration::from_secs(20)).await;
    assert!(follower.accept(state(3, Vec::new())).is_err());
    assert!(follower.confirm(3).is_err() && follower.confirm(5).is_err());
    assert_eq!(code(&follower), "k09.halted.halt");
    advance(Duration::from_secs(10)).await;
    assert_eq!(code(&follower), "k09.halted.halt_state");
}
