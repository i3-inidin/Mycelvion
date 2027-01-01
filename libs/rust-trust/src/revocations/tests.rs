//! What the list of revocations decides, and its age.

use std::time::Duration;

use mycelvion_callctx::Cutoffs;
use mycelvion_contract::with_causes;
use mycelvion_wire::Timestamp;
use tokio::time::{advance, pause};

use super::{FIRST_PAUSE, PAUSE, Revocations, provider};
use crate::local_kernel::LocalKernel;

const PERSON: &str = "p-01h2xcejqtf2nbrexx3vqjhp41";

/// Returns a list that has asked nobody yet, with the stand-in behind it.
async fn list() -> (LocalKernel, Revocations) {
    let kernel = LocalKernel::start().await.unwrap();
    let provider = provider(kernel.revoked.address()).unwrap();
    let calls = kernel.installation.client("k09", provider).await;
    let list = Revocations::new(calls.unwrap());
    (kernel, list)
}

#[tokio::test]
async fn the_list_has_what_was_revoked() {
    let (kernel, list) = list().await;
    let cutoff = |kind: &str| list.revoked_before(kind, PERSON);
    let early = with_causes(cutoff("principal").unwrap_err().as_ref());
    let expected = "k09.halted.provider: no list of revocations from k02 yet";
    assert_eq!(early, expected);
    list.ask().await.unwrap();
    assert_eq!(cutoff("principal").unwrap(), None);
    let start = Timestamp::now();
    kernel.revoked.revoke("principal", PERSON);
    list.ask().await.unwrap();
    assert!(
        cutoff("principal")
            .unwrap()
            .is_some_and(|time| time >= start)
    );
    assert_eq!(cutoff("agent").unwrap(), None);
}

#[tokio::test]
async fn an_old_list_decides_nothing() {
    let (_kernel, list) = list().await;
    assert_eq!(list.pause(), FIRST_PAUSE);
    list.ask().await.unwrap();
    pause();
    advance(Duration::from_secs(58)).await;
    assert!(list.missing().is_none());
    assert_eq!(list.pause(), PAUSE);
    advance(Duration::from_secs(2)).await;
    assert_eq!(list.missing().unwrap().provider(), Some("k02"));
    assert!(list.revoked_before("area", "sales").is_err());
    assert_eq!(list.pause(), FIRST_PAUSE);
}
