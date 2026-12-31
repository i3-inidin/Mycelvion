//! How long a key set counts, and that signatures fit the published keys.

use std::sync::Arc;
use std::time::Duration;

use mycelvion_jose_pq::{Algorithm, Header, KeySet, PublicKey, verify};
use mycelvion_service::local_installation::{Installation, catalogue};
use serde_json::json;
use tokio::join;
use tokio::time::{Instant, advance, pause, resume};

use super::{Keys, provider};
use crate::local_kernel::KeyService;

const TOKENS: &str = "k19.action-token";

/// What K20 knows of the keys, with the stand-in of K18 behind it.
pub(super) struct Setup {
    /// Runs the stand-in as long as it is there.
    _installation: Installation,
    pub(super) service: KeyService,
    pub(super) keys: Keys,
}

pub(super) async fn setup() -> Setup {
    let installation = Installation::new().unwrap();
    let service = KeyService::start(&installation).await.unwrap();
    service.keys.renew(TOKENS, None).unwrap();
    let provider = provider(service.address()).unwrap();
    let calls = installation.client("k20", provider).await.unwrap();
    Setup {
        keys: Keys::new(calls, catalogue("k20").unwrap()),
        service,
        _installation: installation,
    }
}

/// Returns the code of the problem when there are no keys.
async fn refusal(keys: &Keys) -> Option<String> {
    let outcome = keys.of(TOKENS).await;
    outcome.err().map(|problem| problem.code().to_owned())
}

/// Returns the only key identifier of a set.
fn only(set: &KeySet) -> &str {
    let names: Vec<_> = set.iter().map(PublicKey::key_id).collect();
    assert_eq!(names.len(), 1, "{names:?}");
    names[0]
}

#[tokio::test]
async fn signatures_fit_the_published_keys() {
    let Setup { service, keys, .. } = &setup().await;
    let set = keys.of(TOKENS).await.unwrap();
    let payload = json!({"jti": "1"});
    let token = service.keys.token(TOKENS, "sample+jwt", &payload);
    let key_of = |header: &Header| set.find_for(TOKENS, header.key_id.as_deref()?).cloned();
    let message = verify(&token.unwrap(), "sample+jwt", &[Algorithm::MlDsa65], key_of).unwrap();
    assert_eq!(message.payload, br#"{"jti":"1"}"#);

    for (purpose, classical) in [
        ("k11.receipt", Algorithm::Es256),
        ("k11.rule-document", Algorithm::EdDsa),
    ] {
        service.keys.renew(purpose, Some(classical)).unwrap();
        let set = keys.of(purpose).await.unwrap();
        let signed = service.keys.sign(purpose, b"signed for years").unwrap();
        let key_of = |header: &Header| set.find_for(purpose, header.key_id.as_deref()?).cloned();
        assert_eq!(signed.verify(None, key_of).unwrap(), b"signed for years");
    }
}

#[tokio::test]
async fn a_new_key_is_known_after_a_minute() {
    let Setup { service, keys, .. } = &setup().await;
    assert_eq!(
        only(&keys.of(TOKENS).await.unwrap()),
        "k19.action-token/post-quantum@1"
    );
    service.keys.renew(TOKENS, None).unwrap();
    pause();
    advance(Duration::from_secs(59)).await;
    assert_eq!(
        only(&keys.of(TOKENS).await.unwrap()),
        "k19.action-token/post-quantum@1"
    );
    advance(Duration::from_secs(1)).await;
    resume();
    assert_eq!(
        only(&keys.of(TOKENS).await.unwrap()),
        "k19.action-token/post-quantum@2"
    );
}

#[tokio::test]
async fn without_k18_a_set_counts_for_five_minutes() {
    let Setup { service, keys, .. } = &setup().await;
    let set = keys.of(TOKENS).await.unwrap();
    service.fail(Some("halted.provider"));
    pause();
    for _ in 0..4 {
        advance(Duration::from_secs(61)).await;
        assert!(Arc::ptr_eq(&keys.of(TOKENS).await.unwrap(), &set));
    }
    advance(Duration::from_secs(61)).await;
    assert_eq!(refusal(keys).await.unwrap(), "k20.halted.keys");
}

#[tokio::test]
async fn a_failed_question_is_asked_again_after_two_seconds() {
    let Setup { service, keys, .. } = &setup().await;
    service.fail(Some("halted.provider"));
    assert_eq!(refusal(keys).await.unwrap(), "k20.halted.keys");
    service.fail(None);
    pause();
    assert_eq!(refusal(keys).await.unwrap(), "k20.halted.keys");
    advance(Duration::from_secs(2)).await;
    resume();
    assert_eq!(refusal(keys).await, None);
}

#[tokio::test]
async fn a_key_that_is_newer_than_the_set_is_looked_up_at_once() {
    let Setup { service, keys, .. } = &setup().await;
    let old = keys.of(TOKENS).await.unwrap();
    service.keys.renew(TOKENS, None).unwrap();
    assert!(Arc::ptr_eq(&keys.of(TOKENS).await.unwrap(), &old));
    let new = keys.since(TOKENS, Instant::now()).await.unwrap();
    assert_eq!(only(&new), "k19.action-token/post-quantum@2");
    assert!(Arc::ptr_eq(&keys.of(TOKENS).await.unwrap(), &new));
}

#[tokio::test]
async fn many_unknown_keys_cause_one_look() {
    let Setup { service, keys, .. } = &setup().await;
    let old = keys.of(TOKENS).await.unwrap();
    let look = || keys.since(TOKENS, Instant::now());
    let (one, two, three, known) = join!(look(), look(), look(), keys.of(TOKENS));
    for set in [&one, &two, &three] {
        assert!(set.is_ok(), "{set:?}");
    }
    assert_eq!(service.questions(), 2);
    let known = known.unwrap();
    assert!(Arc::ptr_eq(&known, &old), "a known key waits for nobody");
}

#[tokio::test]
async fn without_k18_nobody_knows_whether_an_unknown_key_counts() {
    let Setup { service, keys, .. } = &setup().await;
    let set = keys.of(TOKENS).await.unwrap();
    service.fail(Some("halted.provider"));
    for _ in 0..3 {
        let problem = keys.since(TOKENS, Instant::now()).await.unwrap_err();
        assert_eq!(problem.code(), "k20.halted.keys");
    }
    assert_eq!(service.questions(), 2, "a silent K18 is asked once");
    assert!(Arc::ptr_eq(&keys.of(TOKENS).await.unwrap(), &set));
}
