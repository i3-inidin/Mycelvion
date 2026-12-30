//! The facade between a real database and a key store, which a test can make fail.

use std::future::ready;
use std::sync::{Arc, Mutex};

use k18_keys::adapters::database::{Database, Entries};
use k18_keys::adapters::test_store::TestStore;
use k18_keys::api::RULES;
use k18_keys::domain::Refusal;
use k18_keys::domain::admission::Halts;
use k18_keys::domain::evidence::Evidence;
use k18_keys::domain::facade::{Facade, Ports, SignOrder, Signed, UnwrapOrder, WrapOrder, Wrapped};
use k18_keys::domain::journal::{Journal, JournalRef, Record};
use k18_keys::domain::keys::{KeyVersion, Kind};
use k18_keys::domain::rules::Rules;
use k18_keys::domain::sections::Section;
use k18_keys::domain::store::{Created, Input, KeyStore};
use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::Problem;
use mycelvion_jose_pq::Algorithm;
use mycelvion_wire::{EvidenceRef, KeyRef};
use zeroize::Zeroizing;

use crate::postgres::TestDatabase;

/// The journal of the database, as long as it takes entries.
pub struct Limited {
    entries: Entries,
    /// The entries that it still takes.
    pub left: Mutex<u32>,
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

/// Takes sections as K13 does, unless a test lets it be away.
#[derive(Default)]
pub struct Taken {
    /// Set while it takes nothing.
    pub is_away: Mutex<bool>,
    /// What it has.
    pub sections: Mutex<Vec<Section>>,
}

impl Evidence for Taken {
    fn take_over<'a>(&'a self, section: &'a Section) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        if *self.is_away.lock().unwrap() {
            let refusal = Refusal::Evidence("k13 is away".to_owned());
            return Box::pin(ready(Err(refusal)));
        }
        let mut sections = self.sections.lock().unwrap();
        sections.push(section.clone());
        let place = EvidenceRef {
            sequence: u64::try_from(sections.len()).unwrap(),
            hash: section.content.last_hash.clone(),
        };
        Box::pin(ready(Ok(place)))
    }
}

/// The keys that K14 has halted.
#[derive(Default)]
pub struct HaltedKeys(Mutex<Vec<String>>);

impl HaltedKeys {
    /// Halts these keys and no others.
    pub fn set(&self, keys: &[&str]) {
        *self.0.lock().unwrap() = keys.iter().map(|&key| key.to_owned()).collect();
    }
}

impl Halts for HaltedKeys {
    fn check(&self, _: &Call) -> Result<(), Problem> {
        Ok(())
    }

    fn halted_keys(&self) -> Vec<String> {
        self.0.lock().unwrap().clone()
    }
}

/// A facade with its ports.
pub struct Bench {
    /// The facade.
    pub facade: Facade,
    /// Its journal.
    pub journal: Arc<Limited>,
    /// The evidence chain that it writes to.
    pub evidence: Arc<Taken>,
    /// The halts that it sees.
    pub halts: Arc<HaltedKeys>,
    /// Its database.
    pub database: TestDatabase,
    store: Arc<Counted>,
}

impl Bench {
    /// Connects the facade, and lets the key store show what it can do.
    pub async fn new(lacks: Option<Kind>) -> Self {
        let database = TestDatabase::new().await;
        let access = database.access(database.sign_in()).await;
        let table = Arc::new(Database::open(Arc::clone(&access)).await.unwrap());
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
        let (evidence, halts) = (Arc::new(Taken::default()), Arc::new(HaltedKeys::default()));
        let (used_journal, used_store) = (Arc::clone(&journal), Arc::clone(&store));
        let (used_evidence, used_halts) = (Arc::clone(&evidence), Arc::clone(&halts));
        let sections = Arc::clone(&table);
        let ports = Ports {
            table,
            store: used_store,
            journal: used_journal,
            sections,
            evidence: used_evidence,
            halts: used_halts,
        };
        let facade = Facade::new(Rules::parse(RULES).unwrap(), ports);
        facade.look_after_store().await;
        facade.look_after_evidence().await.unwrap();
        Self {
            facade,
            journal,
            evidence,
            halts,
            database,
            store,
        }
    }

    /// Lets a component sign something with a version of an ML-DSA key.
    pub async fn sign(&self, caller: &str, version: &str) -> Result<Signed, Refusal> {
        let key = KeyRef::parse(version).unwrap();
        let order = SignOrder {
            purpose: key.purpose().to_owned(),
            keys: vec![(Algorithm::MlDsa65, Some(key))],
            inputs: vec![Input::Mu([7; 64])],
        };
        self.facade.sign(&call(caller), order).await
    }

    /// Lets K02 wrap a new data key.
    pub async fn wrap(&self) -> Result<Wrapped, Refusal> {
        let order = WrapOrder {
            purpose: "k02.data".to_owned(),
            ring: None,
            data_key: None,
            context: String::new(),
        };
        self.facade.wrap(&call("k02"), order).await
    }

    /// Lets K02 open a data key again.
    pub async fn open(&self, wrapped: &Wrapped) -> Result<(), Refusal> {
        let order = UnwrapOrder {
            key: wrapped.key.clone(),
            wrapped: wrapped.wrapped.clone(),
            context: String::new(),
        };
        let opened = self.facade.unwrap(&call("k02"), order).await?;
        assert_eq!(Some(opened.plaintext), wrapped.plaintext);
        Ok(())
    }

    /// Returns how often a key was used since the last question.
    pub fn uses(&self) -> u32 {
        std::mem::take(&mut *self.store.uses.lock().unwrap())
    }
}

/// Starts a call of a component.
pub fn call(caller: &str) -> Call {
    Call {
        caller: Some(caller.to_owned()),
        ..Call::start("operations")
    }
}
