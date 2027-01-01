//! What becomes of a request that is blocked before anybody has looked at its token.

use std::sync::Arc;

use http::{HeaderValue, Uri};
use mycelvion_callctx::Call;
use mycelvion_trust::halt::Scope;

use super::super::{Failure, Outcome};
use super::run::{guard, request};
use super::stopped;
use super::world::{World, catalogue};
use crate::domain::block::Block;
use crate::domain::ports::Stop;
use crate::domain::sample::{Sample, Sent, TOKEN};

/// What somebody has changed in a request.
type Change = fn(&mut Sent);

/// A route that nobody knows, and a header that nobody knows.
const CHANGES: [(&str, Change); 2] = [
    ("route", |sent| sent.uri = Uri::from_static("/payments")),
    ("header", |sent| {
        let value = HeaderValue::from_static("1");
        sent.headers.insert("x-other", value);
    }),
];

const CODE: &str = "k20.forbidden.unsupported_request";

#[tokio::test]
async fn a_request_that_nobody_can_read_still_names_its_token() {
    for (check, change) in CHANGES {
        let world = World::new(|world| world.change = change);
        assert_eq!(stopped(&world).await, CODE);
        let record = format!("unsupported_request/{check} of the token []");
        assert_eq!(world.records(), [record]);
        let told = "unsupported_request of a-01h2xcejqtf2nbrexx3vqjhp41 in 7";
        assert_eq!(world.told(), [told]);
    }
}

#[tokio::test]
async fn a_token_that_nobody_can_trust_changes_nothing_but_that_it_is_not_named() {
    for (check, change) in CHANGES {
        let forged = World::new(|world| {
            world.change = change;
            world.forger = Some(Sample::new());
        });
        let without_keys = World::new(|world| {
            world.change = change;
            world.missing = "halted.keys";
        });
        for world in [forged, without_keys] {
            assert_eq!(stopped(&world).await, CODE);
            let record = format!("unsupported_request/{check} of nobody knows []");
            assert_eq!(world.records(), [record]);
            let told = "unsupported_request of nobody knows in 7";
            assert_eq!(world.told(), [told]);
        }
    }
}

/// Stops a request without its body, and returns the code and the token of the answer.
async fn unread(world: &Arc<World>, stop: Stop) -> (String, Option<String>) {
    let (call, sent) = (Call::start("system.tool-call"), request(world));
    let outcome = guard(world).unread(&call, &sent.headers, stop).await;
    let Outcome::Stopped(Failure { problem, token }) = outcome else {
        panic!("{outcome:?}")
    };
    let token = token.map(|claims| claims.id.to_string());
    (problem.code().to_owned(), token)
}

/// A body that is too large.
fn forbidden() -> Stop {
    Block::unsupported("size").into()
}

/// A body that did not arrive.
fn incomplete() -> Stop {
    catalogue().problem("unavailable.incomplete").into()
}

#[tokio::test]
async fn a_request_with_a_forbidden_body_names_its_token_too() {
    let forged = World::new(|world| world.forger = Some(Sample::new()));
    for (world, expected) in [(World::new(|_| ()), Some(TOKEN)), (forged, None)] {
        let (code, token) = unread(&world, forbidden()).await;
        assert_eq!((code.as_str(), token.as_deref()), (CODE, expected));
        assert_eq!(world.told().len(), 1);
    }
}

#[tokio::test]
async fn a_body_that_did_not_arrive_leaves_the_token_as_it_is() {
    let world = World::new(|_| ());
    let ended = unread(&world, incomplete()).await;
    assert_eq!(ended, ("k20.unavailable.incomplete".to_owned(), None));
    assert_eq!(world.records(), [""; 0]);
    assert_eq!(world.told(), [""; 0]);
}

#[tokio::test]
async fn during_a_halt_no_body_uses_up_the_token() {
    let tool = Some((Scope::Tool, "erp-payments"));
    for stop in [forbidden, incomplete] {
        let halted = World::new(|world| world.halted = tool);
        let unknown = World::new(|world| world.missing = "halted.halt_state");
        for (world, reason) in [(halted, "halt"), (unknown, "halt_state")] {
            let ended = unread(&world, stop()).await;
            assert_eq!(ended, (format!("k20.halted.{reason}"), None));
            let record = format!("halted/{reason} of nobody knows []");
            assert_eq!(world.records(), [record]);
            assert_eq!(world.told(), [""; 0]);
        }
    }
}
