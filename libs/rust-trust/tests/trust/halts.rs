//! Following the halt state.

use std::future::{Ready, ready};
use std::sync::Arc;
use std::time::Duration;

use http::StatusCode;
use mycelvion_callctx::Call;
use mycelvion_contract::with_causes;
use mycelvion_service::local_installation::{Installation, catalogue};
use mycelvion_service::{Answer, Outcome, Provided, Request, Server};
use mycelvion_trust::halt::{self, Follower, Scope, Use};
use mycelvion_trust::local_kernel::{LocalKernel, parts};
use mycelvion_wire::Timestamp;
use serde_json::json;
use tokio::time::sleep;

use crate::HALTS;

/// Starts a follower of k09. It ends with the test.
async fn follow(installation: &Installation, address: &str) -> Arc<Follower> {
    let provider = halt::provider(address).unwrap();
    let calls = installation.client("k09", provider).await.unwrap();
    let follower = Arc::new(Follower::new(calls, catalogue("k09").unwrap(), false));
    tokio::spawn(Arc::clone(&follower).run());
    follower
}

/// Waits until a call gets a code; an empty one means that it may go on.
async fn eventually(follower: &Follower, uses: &[Use<'_>], expected: &str) {
    let call = Call::start("operations");
    let mut last = String::new();
    for _ in 0..500 {
        let checked = follower.check_use(&call, uses);
        last = checked.map_or_else(|problem| problem.code().to_owned(), |()| String::new());
        if last == expected {
            return;
        }
        sleep(Duration::from_millis(20)).await;
    }
    panic!("the call gets {last:?}, expected {expected:?}");
}

#[tokio::test]
async fn halts_reach_the_follower_at_once() {
    let kernel = LocalKernel::start().await.unwrap();
    let follower = follow(&kernel.installation, kernel.halts.address()).await;
    eventually(&follower, &[], "").await;
    let mail = [Use {
        scope: Scope::Tool,
        target: "mail",
    }];
    kernel.halts.set(&[(Scope::Tool, "mail")]);
    eventually(&follower, &mail, "k09.halted.halt").await;
    eventually(&follower, &[], "").await;
    kernel.halts.set(&[(Scope::Installation, "")]);
    eventually(&follower, &[], "k09.halted.halt").await;
    kernel.halts.set(&[]);
    eventually(&follower, &mail, "").await;
}

/// Answers without any halt.
fn quiet(_: Arc<()>, _: Request) -> Ready<Outcome> {
    let state = json!({"version": 7, "issued": Timestamp::now(), "halts": []});
    ready(Ok(Answer::json(StatusCode::OK, &state)))
}

#[tokio::test]
async fn the_state_is_asked_for_without_a_stream() {
    let installation = Installation::new().unwrap();
    let provided = Provided::new(HALTS).unwrap();
    let provided = provided.handle("getState", &Arc::new(()), quiet);
    let server = Server::new(parts("k14", provided).unwrap()).unwrap();
    let address = installation.serve("k14", server).await.unwrap();
    let follower = follow(&installation, &address).await;
    eventually(&follower, &[], "").await;
}

#[tokio::test]
async fn a_silent_kill_switch_gives_no_state() {
    let kernel = LocalKernel::start().await.unwrap();
    kernel.halts.silence();
    let follower = follow(&kernel.installation, kernel.halts.address()).await;
    sleep(Duration::from_millis(300)).await;
    eventually(&follower, &[], "k09.halted.halt_state").await;
    let missing = follower.missing().unwrap();
    assert_eq!(missing.provider(), Some("k14"));
    let expected = "k09.halted.halt_state: no halt state from k14 yet";
    assert_eq!(with_causes(&missing), expected);
}
