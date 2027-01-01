//! What K18 says about signatures of a key that is locked for good (K18 LLD 4.7).

use std::sync::Arc;

use k18_keys::adapters::database::{Entries, STEPS};
use k18_keys::domain::Refusal;
use k18_keys::domain::facade::{SignOrder, Signed};
use k18_keys::domain::journal::{Journal, JournalRef, Outcome, Record};
use k18_keys::domain::signatures::Claim;
use k18_keys::domain::store::Input;
use mycelvion_jose_pq::{Algorithm, PublicKey};
use mycelvion_store::Database;
use mycelvion_wire::{Hash, KeyRef};

use crate::bench::{Bench, call, code};
use crate::postgres::TestDatabase;

const PURPOSE: &str = "k13.checkpoint";
const CLASSICAL: &str = "k13.checkpoint/classical@1";
const POST_QUANTUM: &str = "k13.checkpoint/post-quantum@1";

/// Lets K13 sign a checkpoint, and returns the signatures as it asks about them later.
async fn checkpoint(bench: &Bench, tree: &[u8]) -> (Signed, Vec<Claim>) {
    let key = KeyRef::parse(POST_QUANTUM).unwrap();
    let mu = [tree[0]; 64];
    let order = SignOrder {
        purpose: PURPOSE.to_owned(),
        keys: vec![(Algorithm::EdDsa, None), (Algorithm::MlDsa65, Some(key))],
        inputs: vec![Input::Statement(tree.to_vec()), Input::Mu(mu)],
    };
    let signed = bench.facade.sign(&call("k13"), order).await.unwrap();
    let inputs = [Hash::sha256(tree), Hash::sha256(&mu)];
    let signatures = signed.signatures.iter().zip(inputs);
    let claims = signatures.map(|(signature, input)| Claim {
        key: signature.key.clone(),
        input,
        signature: Hash::sha256(&signature.value),
    });
    let claims = claims.collect();
    (signed, claims)
}

/// Asks as K13 does and returns the place of the entry, if there is one.
async fn ask(bench: &Bench, claims: &[Claim]) -> Result<Option<JournalRef>, Refusal> {
    let k13 = call("k13-acceptor");
    let found = bench.facade.confirm(&k13, PURPOSE, claims.to_vec()).await?;
    Ok(found.map(|entry| entry.place))
}

/// Returns the locked versions, and whether K18 has the time of the lock.
async fn locked(bench: &Bench) -> Vec<(String, bool)> {
    let locked = bench.facade.locked_keys(&call("k13"), PURPOSE).await;
    let locked = locked.unwrap().into_iter();
    locked
        .map(|one| (one.key.key_id().to_owned(), one.locked_at.is_some()))
        .collect()
}

#[tokio::test]
async fn a_locked_key_is_known_and_its_signatures_are_confirmed() {
    let bench = Bench::new(None).await;
    let (signed, mut claims) = checkpoint(&bench, b"tree").await;
    assert_eq!(locked(&bench).await, [] as [(String, bool); 0]);
    let published = async || {
        let keys = bench.facade.verification_keys(PURPOSE, None).await;
        let keys = keys.unwrap();
        let names: Vec<_> = keys.iter().map(PublicKey::key_id).collect();
        names.contains(&POST_QUANTUM)
    };
    assert!(published().await);

    // Everything stands still: the key, the platform and K13.
    bench.halts.set(&[POST_QUANTUM]);
    *bench.halts.is_everything.lock().unwrap() = true;
    *bench.evidence.is_away.lock().unwrap() = true;
    assert_eq!(locked(&bench).await, [(POST_QUANTUM.to_owned(), false)]);
    assert!(!published().await);
    // The lock does not wait for K13, but its entry does.
    let failed = code(bench.facade.keep_house().await);
    assert_eq!(failed.as_deref(), Some("halted.evidence"));
    bench.halts.set(&[]);
    assert_eq!(locked(&bench).await, [(POST_QUANTUM.to_owned(), true)]);
    assert!(!published().await);

    for _ in 0..2 {
        let place = ask(&bench, &claims).await.unwrap();
        assert_eq!(place.as_ref(), Some(&signed.entry));
        claims.reverse();
    }
}

#[tokio::test]
async fn only_what_one_call_has_made_is_confirmed() {
    let bench = Bench::new(None).await;
    let (_, claims) = checkpoint(&bench, b"tree").await;
    let (_, others) = checkpoint(&bench, b"other").await;
    let other = Hash::sha256(b"something else");
    let changed = |change: fn(&mut Claim, Hash)| {
        let mut claims = claims.clone();
        change(&mut claims[1], other.clone());
        claims
    };
    let next = KeyRef::parse("k13.checkpoint/post-quantum@2").unwrap();
    let mut by_next = claims.clone();
    by_next[1].key = next;
    for asked in [
        changed(|claim, hash| claim.signature = hash),
        changed(|claim, hash| claim.input = hash),
        by_next,
        vec![claims[0].clone(), others[1].clone()],
    ] {
        assert_eq!(ask(&bench, &asked).await.unwrap(), None, "{asked:?}");
    }
    for known in [claims, others] {
        assert!(ask(&bench, &known).await.unwrap().is_some());
    }
}

#[tokio::test]
async fn only_the_component_that_signs_learns_it() {
    let bench = Bench::new(None).await;
    let (_, claims) = checkpoint(&bench, b"tree").await;
    for (caller, purpose, expected) in [
        ("k14", PURPOSE, "forbidden.rule"),
        ("k03", "k03.policy", "invalid.not_found"),
        ("k13", "k13.unknown", "forbidden.rule"),
    ] {
        let caller = call(caller);
        let refused = [
            code(bench.facade.locked_keys(&caller, purpose).await),
            code(bench.facade.confirm(&caller, purpose, claims.clone()).await),
        ];
        for refused in refused {
            assert_eq!(refused.as_deref(), Some(expected));
        }
    }
    let (first, second) = (&claims[0], &claims[1]);
    let foreign = Claim {
        key: KeyRef::parse("k14.release/post-quantum@1").unwrap(),
        ..second.clone()
    };
    for asked in [
        vec![first.clone()],
        vec![first.clone(), first.clone()],
        vec![first.clone(), foreign],
        vec![first.clone(), second.clone(), second.clone()],
    ] {
        let refused = code(ask(&bench, &asked).await);
        assert_eq!(refused.as_deref(), Some("invalid.request"), "{asked:?}");
    }
}

#[tokio::test]
async fn a_journal_that_cannot_be_read_is_no_answer() {
    let bench = Bench::new(None).await;
    let (_, claims) = checkpoint(&bench, b"tree").await;
    bench.database.lock_out().await;
    let refused = code(ask(&bench, &claims).await);
    assert_eq!(refused.as_deref(), Some("halted.journal"));
}

#[tokio::test]
async fn an_entry_from_before_the_index_is_found_until_it_goes() {
    let database = TestDatabase::new().await;
    let access = database.access(database.sign_in()).await;
    let before = Database::open(access, &STEPS[..6]).await.unwrap();
    let (entries, writer) = Entries::new(Arc::clone(before.access()));
    let writer = tokio::spawn(async { drop(writer.await) });
    let keys = [CLASSICAL, POST_QUANTUM].map(|key| KeyRef::parse(key).unwrap());
    let claims = keys.map(|key| Claim {
        input: Hash::sha256(b"tree"),
        signature: Hash::sha256(key.as_str().as_bytes()),
        key,
    });
    let record = Record {
        keys: claims.iter().map(|claim| claim.key.clone()).collect(),
        inputs: claims.iter().map(|claim| claim.input.clone()).collect(),
        outputs: claims.iter().map(|claim| claim.signature.clone()).collect(),
        result: Outcome::Ok,
        ..Record::of(&call("k13"), "sign")
    };
    let place = entries.write(record).await.unwrap();
    drop(entries);
    writer.await.unwrap();

    let keys = database.keys();
    let bench = Bench::start(Arc::new(database), Arc::default(), None, keys).await;
    assert_eq!(ask(&bench, &claims).await.unwrap(), Some(place));
    let session = bench.database.open().await;
    // The journal of this test keeps nothing, so that an entry can go before its time.
    let go = "DROP TRIGGER entry_is_kept ON journal;
        DELETE FROM journal WHERE strpos(entry, '\"outputs\"') > 0";
    session.batch_execute(go).await.unwrap();
    assert_eq!(ask(&bench, &claims).await.unwrap(), None);
}
