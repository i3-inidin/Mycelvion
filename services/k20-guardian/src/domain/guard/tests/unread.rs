//! What becomes of a request that is blocked before anybody has looked at its token.

use http::{HeaderValue, Uri};
use mycelvion_callctx::Call;

use super::super::{Failure, Outcome};
use super::run::{guard, request};
use super::stopped;
use super::world::World;
use crate::domain::block::Block;
use crate::domain::sample::{Sample, Sent, TOKEN};

/// A route that nobody knows, and a header that nobody knows.
const CHANGES: [(&str, fn(&mut Sent)); 2] = [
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

#[tokio::test]
async fn a_request_without_a_readable_body_names_its_token_too() {
    let forged = World::new(|world| world.forger = Some(Sample::new()));
    for (world, expected) in [(World::new(|_| ()), Some(TOKEN)), (forged, None)] {
        let (call, sent) = (Call::start("system.tool-call"), request(&world));
        let block = Block::unsupported("size");
        let outcome = guard(&world).block(&call, &sent.headers, block).await;
        let Outcome::Stopped(Failure { problem, token }) = outcome else {
            panic!("{outcome:?}")
        };
        assert_eq!(problem.code(), CODE);
        assert_eq!(token.as_ref().map(|claims| claims.id.as_str()), expected);
    }
}
