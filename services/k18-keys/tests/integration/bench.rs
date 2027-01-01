//! The facade between a real database and a key store, both of which a test can make fail.

mod around;

use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicU32, Ordering};
use std::time::Duration;

use k18_keys::adapters::database::Entries;
use k18_keys::adapters::test_store::TestStore;
use k18_keys::api::RULES;
use k18_keys::domain::Refusal;
use k18_keys::domain::facade::{Facade, Ports, SignOrder, Signed, UnwrapOrder, WrapOrder, Wrapped};
use k18_keys::domain::keys::Kind;
use k18_keys::domain::rules::Rules;
use k18_keys::domain::store::Input;
use mycelvion_callctx::Call;
use mycelvion_jose_pq::{Algorithm, Header, SignatureSet};
use mycelvion_wire::KeyRef;

pub use self::around::Taken;
use self::around::{Counted, Halted, Held, Limited};
use crate::postgres::TestDatabase;
use crate::running::until;

/// How long backups keep what is destroyed.
pub const BACKUPS: Duration = Duration::from_hours(720);

/// A facade with its ports.
pub struct Bench {
    /// The facade.
    pub facade: Facade,
    /// Its journal.
    pub journal: Arc<Limited>,
    /// Its key store.
    pub store: Arc<Counted>,
    /// The evidence chain that it writes to.
    pub evidence: Arc<Taken>,
    /// The halts that it sees.
    pub halts: Arc<Halted>,
    /// The legal holds that it asks for.
    pub holds: Arc<Held>,
    /// The lowest number that a new version may have. The tests count from 1, unless they are about
    /// the numbers.
    pub numbers: Arc<AtomicU32>,
    /// Its database.
    pub database: Arc<TestDatabase>,
}

impl Bench {
    /// Connects the facade, and lets the key store show what it can do.
    pub async fn new(lacks: Option<Kind>) -> Self {
        let database = Arc::new(TestDatabase::new().await);
        let keys = database.keys();
        Self::start(database, Arc::default(), lacks, keys).await
    }

    /// Makes a copy of the database and of the key store, and waits until the facade has new
    /// connections.
    pub async fn back_up(&self) {
        self.database.back_up().await;
        until(async || {
            let compared = self.facade.compare().await;
            compared.is_ok() && self.wrap().await.is_ok()
        })
        .await;
    }

    /// Puts the last copy of the database and of the key store back, and starts the facade again.
    pub async fn put_back(self) -> Self {
        self.database.put_back().await;
        self.restart().await
    }

    /// Starts the facade again with the same database.
    pub async fn restart(self) -> Self {
        let keys = self.database.keys();
        Self::start(self.database, self.evidence, None, keys).await
    }

    /// Lets time pass since the database was used.
    pub async fn rest(&self, time: &str) {
        let statement = format!(
            "UPDATE comparison SET until = until - interval '{time}',
                running = running - interval '{time}'"
        );
        self.change(&statement).await;
    }

    /// Starts a facade with a database, the evidence chain and the file of a key store. While K13
    /// is away or says something unusable, the facade cannot compare the first two.
    pub async fn start(
        database: Arc<TestDatabase>,
        evidence: Arc<Taken>,
        without: Option<Kind>,
        keys: PathBuf,
    ) -> Self {
        let table = Arc::new(database.tables().await);
        let (entries, writer) = Entries::new(Arc::clone(table.access()));
        tokio::spawn(async { drop(writer.await) });
        let store = TestStore::open(keys).unwrap();
        let store = Arc::new(Counted::new(store, without));
        let journal = Arc::new(Limited::new(entries));
        let (halts, holds): (Arc<Halted>, Arc<Held>) = (Arc::default(), Arc::default());
        let (used_journal, used_store) = (Arc::clone(&journal), Arc::clone(&store));
        let (used_evidence, used_halts) = (Arc::clone(&evidence), Arc::clone(&halts));
        let (sections, destructions) = (Arc::clone(&table), Arc::clone(&table));
        let (list, locks) = (Arc::clone(&table), Arc::clone(&table));
        let signatures = Arc::clone(&table);
        let used_holds = Arc::clone(&holds);
        let numbers = Arc::new(AtomicU32::new(1));
        let used_numbers = Arc::clone(&numbers);
        let ports = Ports {
            table,
            store: used_store,
            journal: used_journal,
            sections,
            signatures,
            destructions,
            list,
            locks,
            evidence: used_evidence,
            halts: used_halts,
            holds: used_holds,
            numbers: Box::new(move || used_numbers.load(Ordering::Relaxed)),
        };
        let facade = Facade::new(Rules::parse(RULES).unwrap(), BACKUPS, ports);
        facade.look_after_evidence().await.unwrap();
        let is_refused = !evidence.answers();
        assert_eq!(facade.compare().await.is_err(), is_refused);
        facade.look_after_store().await;
        Self {
            facade,
            journal,
            store,
            evidence,
            halts,
            holds,
            numbers,
            database,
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

    /// Lets the component of a purpose open a data key again.
    pub async fn open(&self, wrapped: &Wrapped) -> Result<(), Refusal> {
        let order = UnwrapOrder {
            key: wrapped.key.clone(),
            wrapped: wrapped.wrapped.clone(),
            context: String::new(),
        };
        let (component, _) = wrapped.key.purpose().split_once('.').unwrap();
        let opened = self.facade.unwrap(&call(component), order).await?;
        assert_eq!(Some(opened.plaintext), wrapped.plaintext);
        Ok(())
    }

    /// Returns how often a key was used since the last question.
    pub fn uses(&self) -> u32 {
        std::mem::take(&mut *self.store.uses.lock().unwrap())
    }

    /// Lets time pass for the keys of a purpose.
    pub async fn pass(&self, purpose: &str, time: &str) {
        let statement = format!(
            "UPDATE keys SET active_from = active_from - interval '{time}',
                replaced_at = replaced_at - interval '{time}' WHERE purpose = '{purpose}'"
        );
        self.change(&statement).await;
    }

    /// Changes something in the database.
    pub async fn change(&self, statement: &str) {
        let session = self.database.open().await;
        session.batch_execute(statement).await.unwrap();
    }

    /// Checks that K18 has signed something with both keys of its journal.
    pub async fn verifies(&self, statement: &[u8], signature: &SignatureSet) {
        let keys = self.facade.verification_keys("k18.journal", None).await;
        let keys = keys.unwrap();
        let key_of = |header: &Header| keys.find(header.key_id.as_deref()?).cloned();
        signature.verify(Some(statement), key_of).unwrap();
    }
}

/// Starts a call of a component.
pub fn call(caller: &str) -> Call {
    Call {
        caller: Some(caller.to_owned()),
        ..Call::start("operations")
    }
}

/// Returns the code of a refusal.
pub fn code<T>(done: Result<T, Refusal>) -> Option<String> {
    done.err().map(|refusal| refusal.code().to_owned())
}
