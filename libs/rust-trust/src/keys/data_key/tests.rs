//! What a data key protects, and when it stops to do so.

use std::time::Duration;

use base64::prelude::{BASE64_STANDARD, Engine as _};
use mycelvion_callctx::Call;
use mycelvion_contract::Problem;
use mycelvion_wire::KeyRef;
use serde_json::json;
use tokio::time::{advance, pause};

use super::{Created, DataKey, Opened, SealError};
use crate::keys::Keys;
use crate::keys::tests::{Setup, setup};

const PURPOSE: &str = "k20.data";
const BINDING: &str = "sends";

/// Creates a data key that has to be there.
async fn created(keys: &Keys) -> DataKey {
    let call = Call::start("system.sample");
    let made = keys.new_data_key(&call, PURPOSE, BINDING).await;
    made.unwrap()
}

/// Lets K18 open the stored form of a data key.
async fn opened(keys: &Keys, stored: &DataKey, binding: &str) -> Result<DataKey, Problem> {
    let call = Call::start("system.sample");
    let (key, wrapped) = (stored.key().clone(), stored.wrapped().to_vec());
    keys.open_data_key(&call, key, wrapped, binding).await
}

/// Returns the code of the problem in place of a data key.
fn refusal(outcome: Result<DataKey, Problem>) -> String {
    let problem = outcome.err().expect("there is a data key");
    problem.code().to_owned()
}

#[tokio::test]
async fn sealed_data_belongs_to_its_place() {
    let Setup { keys, .. } = &setup().await;
    let key = created(keys).await;
    let sealed = key.seal(b"to nobody", "sends/1/recipient").unwrap();
    assert!(!sealed.windows(9).any(|part| part == b"to nobody"));
    let again = key.seal(b"to nobody", "sends/1/recipient").unwrap();
    assert_ne!(sealed, again, "the same nonce twice");
    let open = |sealed: &[u8], place| key.open(sealed, place).map(|data| data.to_vec());
    assert_eq!(open(&sealed, "sends/1/recipient").unwrap(), b"to nobody");

    let moved = open(&sealed, "sends/2/recipient");
    assert_eq!(moved, Err(SealError::Changed));
    let mut changed = sealed.clone();
    *changed.last_mut().unwrap() ^= 1;
    for damaged in [&changed[..], &sealed[..20], &sealed[..5], &[]] {
        let outcome = open(damaged, "sends/1/recipient");
        assert_eq!(outcome, Err(SealError::Changed));
    }
    let other = created(keys).await.open(&sealed, "sends/1/recipient");
    assert_eq!(other.err(), Some(SealError::Changed));
}

#[tokio::test]
async fn an_index_finds_a_text_without_showing_it() {
    let Setup { keys, .. } = &setup().await;
    let key = created(keys).await;
    let index = key.index("a@example.org", "address").unwrap();
    let stored = opened(keys, &key, BINDING).await.unwrap();
    assert_eq!(stored.index("a@example.org", "address"), Ok(index));

    assert_ne!(key.index("b@example.org", "address"), Ok(index));
    assert_ne!(key.index("a@example.org", "domain"), Ok(index));
    let other = created(keys).await;
    assert_ne!(other.index("a@example.org", "address"), Ok(index));
}

#[tokio::test]
async fn k18_opens_a_data_key_only_with_its_binding() {
    let Setup { keys, .. } = &setup().await;
    let key = created(keys).await;
    assert_eq!(key.key().purpose(), PURPOSE);
    let sealed = key.seal(b"text", "place").unwrap();
    let again = opened(keys, &key, BINDING).await.unwrap();
    assert_eq!(*again.open(&sealed, "place").unwrap(), b"text");

    // A stored key that K18 does not know is a defect, never a reason to go on without it.
    let other_binding = opened(keys, &key, "other").await;
    assert_eq!(refusal(other_binding), "k20.internal.unexpected");
    let unknown = KeyRef::parse("k20.data/main@7").unwrap();
    let call = Call::start("system.sample");
    let wrapped = key.wrapped().to_vec();
    let outcome = keys.open_data_key(&call, unknown, wrapped, BINDING).await;
    assert_eq!(refusal(outcome), "k20.internal.unexpected");
}

#[tokio::test]
async fn after_five_minutes_a_data_key_does_nothing() {
    let Setup { keys, .. } = &setup().await;
    let new = created(keys).await;
    let stored = opened(keys, &new, BINDING).await.unwrap();
    pause();
    advance(Duration::from_secs(290)).await;
    assert!(new.is_usable());
    let sealed = new.seal(b"text", "place").unwrap();
    assert!(stored.open(&sealed, "place").is_ok());
    advance(Duration::from_secs(10)).await;
    for key in [&new, &stored] {
        assert!(!key.is_usable());
        assert_eq!(key.seal(b"text", "place"), Err(SealError::Expired));
        assert_eq!(key.index("text", "place"), Err(SealError::Expired));
        let outcome = key.open(&sealed, "place");
        assert_eq!(outcome.err(), Some(SealError::Expired));
    }
}

#[tokio::test]
async fn without_k18_there_is_no_data_key() {
    let Setup { service, keys, .. } = &setup().await;
    let key = created(keys).await;
    service.fail(Some("halted.provider"));
    let call = Call::start("system.sample");
    let new = keys.new_data_key(&call, PURPOSE, BINDING).await;
    assert_eq!(refusal(new), "k20.halted.keys");
    let stored = opened(keys, &key, BINDING).await;
    assert_eq!(refusal(stored), "k20.halted.keys");
}

#[test]
fn an_answer_with_another_kind_of_key_is_not_used() {
    let answer = |plaintext: &str| {
        let new = json!({"key": "k20.data/main@1", "wrapped": "AAAA", "plaintext": plaintext});
        let stored = json!({"valid_until": "2026-12-31T12:00:00.000Z", "plaintext": plaintext});
        let new = serde_json::from_value::<Created>(new).is_ok();
        let stored = serde_json::from_value::<Opened>(stored).is_ok();
        assert_eq!(new, stored);
        new
    };
    assert!(answer(&BASE64_STANDARD.encode([7; 32])));
    assert!(!answer(&BASE64_STANDARD.encode([7; 16])));
    assert!(!answer(&BASE64_STANDARD.encode([7; 33])));
    assert!(!answer("not Base64"));
}
