//! What every key store must do for the facade.

use std::path::PathBuf;

use k18_keys::adapters::test_store::TestStore;
use k18_keys::domain::keys::{KeyVersion, Kind, reference};
use k18_keys::domain::store::{Input, KeyStore};
use mycelvion_jose_pq::{Algorithm, PublicKey};
use mycelvion_wire::{Id, Timestamp};

const MESSAGE: &[u8] = b"what is signed";

/// Creates a key as the facade does.
pub async fn created(store: &dyn KeyStore, key: &str, kind: Kind) -> KeyVersion {
    let reference = reference(key, 1).unwrap();
    let created = store.create(&reference, kind).await.unwrap();
    let now = Timestamp::now();
    KeyVersion {
        reference,
        kind,
        store: store.name().to_owned(),
        store_id: created.id,
        public_key: created.public_key,
        created: now,
        active_from: now,
        replaced_at: None,
        locked_at: None,
        destroyed_at: None,
    }
}

/// Every signature verifies with the public key that the store has returned.
pub async fn signs(store: &dyn KeyStore) {
    for algorithm in [Algorithm::Es256, Algorithm::EdDsa, Algorithm::MlDsa65] {
        let name = format!("k18.journal/{}", algorithm.name().to_lowercase());
        let key = created(store, &name, Kind::Signing(algorithm)).await;
        let input = Input::of(MESSAGE, &key).unwrap();
        let signature = store.sign(&key, &input).await.unwrap();
        let raw = key.public_key.as_deref().unwrap();
        let public_key = PublicKey::new(algorithm, None, raw).unwrap();
        public_key.verify(MESSAGE, &signature).unwrap();
        public_key.verify(b"else", &signature).unwrap_err();
        let again = created(store, &name, Kind::Signing(algorithm)).await;
        assert_eq!(again.store_id, key.store_id);
        assert_eq!(again.public_key, key.public_key, "the same key");
    }
}

/// A data key opens only with its key, its context and unchanged.
pub async fn wraps(store: &dyn KeyStore) {
    let key = created(store, "k02.data/main", Kind::Wrapping).await;
    let other = created(store, "k13.data/main", Kind::Wrapping).await;
    assert_eq!(key.public_key, None);
    let data_key = [7; 32];
    let wrapped = store.wrap(&key, &data_key, b"context").await.unwrap();
    let opened = store.open(&key, &wrapped, b"context").await.unwrap();
    assert_eq!(*opened, data_key);
    let again = store.wrap(&key, &data_key, b"context").await.unwrap();
    assert_ne!(
        again, wrapped,
        "nobody sees that two data keys are the same"
    );
    let mut changed = wrapped.clone();
    changed[20] ^= 1;
    let wrong: [(&KeyVersion, &[u8], &[u8]); 4] = [
        (&other, &wrapped, b"context"),
        (&key, &wrapped, b"other"),
        (&key, &changed, b"context"),
        (&key, &wrapped[..5], b"context"),
    ];
    for (key, wrapped, context) in wrong {
        let refused = store.open(key, wrapped, context).await.unwrap_err();
        assert_eq!(refused.code(), "invalid.request");
    }
}

/// A destroyed key opens and signs nothing any more, and nobody minds when it is destroyed again.
pub async fn destroys(store: &dyn KeyStore) {
    let key = created(store, "k12.user/one", Kind::Wrapping).await;
    let other = created(store, "k12.user/other", Kind::Wrapping).await;
    let lost = store.wrap(&key, &[7; 32], b"").await.unwrap();
    let kept = store.wrap(&other, &[7; 32], b"").await.unwrap();
    assert!(store.has(&key.reference).await.unwrap());
    for _ in 0..2 {
        store.destroy(&key).await.unwrap();
        assert!(!store.has(&key.reference).await.unwrap());
        let refused = store.open(&key, &lost, b"").await.unwrap_err();
        assert_eq!(refused.code(), "halted.store");
    }
    store.open(&other, &kept, b"").await.unwrap();
    let kind = Kind::Signing(Algorithm::EdDsa);
    let key = created(store, "k03.policy/classical", kind).await;
    store.destroy(&key).await.unwrap();
    let input = Input::of(MESSAGE, &key).unwrap();
    let refused = store.sign(&key, &input).await.unwrap_err();
    assert_eq!(refused.code(), "halted.store");
}

/// Returns a file that no other test uses.
pub fn file() -> PathBuf {
    PathBuf::from(env!("CARGO_TARGET_TMPDIR")).join(Id::generate().as_str())
}

#[tokio::test]
async fn the_test_store_serves_every_kind_of_key() {
    let store = TestStore::open(file()).unwrap();
    signs(&store).await;
    wraps(&store).await;
    destroys(&store).await;
}

#[tokio::test]
async fn the_test_store_finds_its_keys_after_a_restart() {
    let file = file();
    let store = TestStore::open(file.clone()).unwrap();
    let key = created(&store, "k02.data/main", Kind::Wrapping).await;
    let wrapped = store.wrap(&key, &[7; 32], b"").await.unwrap();
    let store = TestStore::open(file.clone()).unwrap();
    let opened = store.open(&key, &wrapped, b"").await.unwrap();
    assert_eq!(*opened, [7; 32]);
    store.destroy(&key).await.unwrap();
    let store = TestStore::open(file).unwrap();
    let refused = store.open(&key, &wrapped, b"").await.unwrap_err();
    assert_eq!(
        refused.code(),
        "halted.store",
        "a lost key is no mistake of the caller"
    );
}
