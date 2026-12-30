//! The facade between a real database and a key store, when one of them does not do its part.

use std::future::ready;
use std::sync::{Arc, Mutex};

use k18_keys::adapters::database::{Database, Entries};
use k18_keys::adapters::test_store::TestStore;
use k18_keys::api::RULES;
use k18_keys::domain::Refusal;
use k18_keys::domain::admission::Halts;
use k18_keys::domain::facade::{Facade, Ports, SignOrder, Signed, WrapOrder};
use k18_keys::domain::journal::{Journal, JournalRef, Record};
use k18_keys::domain::keys::{KeyVersion, Kind};
use k18_keys::domain::rules::Rules;
use k18_keys::domain::store::{Created, Input, KeyStore};
use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::Problem;
use mycelvion_jose_pq::Algorithm;
use mycelvion_wire::KeyRef;
use serde_json::{Value, json};
use zeroize::Zeroizing;

use crate::postgres::TestDatabase;

/// The journal of the database, as long as it takes entries.
struct Limited {
    entries: Entries,
    left: Mutex<u32>,
}

impl Journal for Limited {
    fn write(&self, record: Record) -> Pending<'_, Result<JournalRef, Refusal>> {
        let mut left = self.left.lock().unwrap();
        if *left == 0 {
            return Box::pin(ready(Err(Refusal::Journal("it is full".into()))));
        }
        *left -= 1;
        self.entries.write(record)
    }
}

/// A key store that may lack an algorithm and counts how often a key is used.
struct Counted {
    store: TestStore,
    lacks: Option<Kind>,
    uses: Mutex<u32>,
}

impl Counted {
    fn count(&self) {
        *self.uses.lock().unwrap() += 1;
    }
}

impl KeyStore for Counted {
    fn name(&self) -> &'static str {
        self.store.name()
    }

    fn check(&self) -> Pending<'_, Result<(), Refusal>> {
        self.store.check()
    }

    fn create<'a>(
        &'a self,
        version: &'a KeyRef,
        kind: Kind,
    ) -> Pending<'a, Result<Created, Refusal>> {
        if self.lacks == Some(kind) {
            return Box::pin(ready(Err(Refusal::Store("it has no such keys".into()))));
        }
        self.store.create(version, kind)
    }

    fn sign<'a>(
        &'a self,
        key: &'a KeyVersion,
        input: &'a Input,
    ) -> Pending<'a, Result<Vec<u8>, Refusal>> {
        self.count();
        self.store.sign(key, input)
    }

    fn wrap<'a>(
        &'a self,
        key: &'a KeyVersion,
        data_key: &'a [u8],
        context: &'a [u8],
    ) -> Pending<'a, Result<Vec<u8>, Refusal>> {
        self.count();
        self.store.wrap(key, data_key, context)
    }

    fn open<'a>(
        &'a self,
        key: &'a KeyVersion,
        wrapped: &'a [u8],
        context: &'a [u8],
    ) -> Pending<'a, Result<Zeroizing<Vec<u8>>, Refusal>> {
        self.store.open(key, wrapped, context)
    }
}

/// Nothing is halted.
struct NoHalts;

impl Halts for NoHalts {
    fn check(&self, _: &Call) -> Result<(), Problem> {
        Ok(())
    }

    fn halted_keys(&self) -> Vec<String> {
        Vec::new()
    }
}

/// A facade with its ports, which a test can make fail.
struct Bench {
    facade: Facade,
    journal: Arc<Limited>,
    store: Arc<Counted>,
    _database: TestDatabase,
}

impl Bench {
    /// Connects the facade, and lets the key store show what it can do.
    async fn new(lacks: Option<Kind>) -> Self {
        let database = TestDatabase::new().await;
        let access = database.access(database.sign_in()).await;
        let table = Database::open(Arc::clone(&access)).await.unwrap();
        let (entries, writer) = Entries::new(access);
        tokio::spawn(async { drop(writer.await) });
        let journal = Arc::new(Limited {
            entries,
            left: Mutex::new(u32::MAX),
        });
        let store = Arc::new(Counted {
            store: TestStore::open(database.directory.join("keys.json")).unwrap(),
            lacks,
            uses: Mutex::new(0),
        });
        let (used_journal, used_store) = (Arc::clone(&journal), Arc::clone(&store));
        let ports = Ports {
            table: Arc::new(table),
            store: used_store,
            journal: used_journal,
            halts: Arc::new(NoHalts),
        };
        let facade = Facade::new(Rules::parse(RULES).unwrap(), ports);
        facade.look_after_store().await;
        Self {
            facade,
            journal,
            store,
            _database: database,
        }
    }

    /// Lets a component sign something with the ML-DSA key of a purpose.
    async fn sign(&self, caller: &str, purpose: &str) -> Result<Signed, Refusal> {
        let key = KeyRef::parse(format!("{purpose}/post-quantum@1")).unwrap();
        let order = SignOrder {
            purpose: purpose.to_owned(),
            keys: vec![(Algorithm::MlDsa65, Some(key))],
            inputs: vec![Input::Mu([7; 64])],
        };
        self.facade.sign(&call(caller), order).await
    }

    async fn wrap(&self) -> Result<(), Refusal> {
        let order = WrapOrder {
            purpose: "k02.data".to_owned(),
            ring: None,
            data_key: None,
            context: String::new(),
        };
        let wrapped = self.facade.wrap(&call("k02"), order).await;
        wrapped.map(|_| ())
    }

    /// Returns how often a key was used since the last question.
    fn uses(&self) -> u32 {
        std::mem::take(&mut *self.store.uses.lock().unwrap())
    }

    fn health(&self) -> Value {
        json!(self.facade.health())
    }
}

fn call(caller: &str) -> Call {
    Call {
        caller: Some(caller.to_owned()),
        ..Call::start("operations")
    }
}

#[tokio::test]
async fn nothing_leaves_without_its_entries() {
    let bench = Bench::new(None).await;
    bench.uses();
    // The first entry is that of the request, the second that of the result.
    for (entries, uses, expected) in [
        (0, 0, Some("halted.journal")),
        (1, 1, Some("halted.journal")),
        (2, 1, None),
    ] {
        *bench.journal.left.lock().unwrap() = entries;
        let signed = bench.sign("k19", "k19.action-token").await.err();
        assert_eq!(signed.as_ref().map(Refusal::code), expected);
        assert_eq!(bench.uses(), uses);
        *bench.journal.left.lock().unwrap() = entries;
        let wrapped = bench.wrap().await.err();
        assert_eq!(wrapped.as_ref().map(Refusal::code), expected);
        assert_eq!(bench.uses(), uses);
    }
}

#[tokio::test]
async fn a_refusal_that_nobody_can_write_down_is_a_failure() {
    let bench = Bench::new(None).await;
    let refused = bench.sign("k02", "k19.action-token").await.unwrap_err();
    assert_eq!(refused.code(), "forbidden.rule");
    *bench.journal.left.lock().unwrap() = 0;
    let refused = bench.sign("k02", "k19.action-token").await.unwrap_err();
    assert_eq!(refused.code(), "halted.journal");
}

#[tokio::test]
async fn a_purpose_is_served_only_with_all_its_algorithms() {
    let bench = Bench::new(Some(Kind::Signing(Algorithm::EdDsa))).await;
    let health = bench.health();
    assert_eq!(health["state"], "degraded");
    let reason = health["reason"].as_str().unwrap();
    assert!(
        reason.contains("k03.policy") && !reason.contains("k19"),
        "{reason}"
    );
    let capabilities = &health["adapters"][0]["capabilities"];
    assert_eq!(capabilities, &json!(["A256GCM", "ES256", "ML-DSA-65"]));
    bench.sign("k19", "k19.action-token").await.unwrap();
    let one_of_two = bench.sign("k03", "k03.policy").await.unwrap_err();
    assert_eq!(one_of_two.code(), "invalid.request");
    let key = KeyRef::parse("k03.policy/post-quantum@1").unwrap();
    let both = SignOrder {
        purpose: "k03.policy".to_owned(),
        keys: vec![(Algorithm::EdDsa, None), (Algorithm::MlDsa65, Some(key))],
        inputs: vec![Input::Statement(b"policy".to_vec()), Input::Mu([7; 64])],
    };
    let refused = bench.facade.sign(&call("k03"), both).await.unwrap_err();
    assert_eq!(refused.code(), "halted.store");
}
