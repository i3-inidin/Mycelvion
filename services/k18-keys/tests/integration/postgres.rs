//! What a unit finds in a test: an empty database in the PostgreSQL of all tests, and a directory
//! for its state.

use std::fs;
use std::path::PathBuf;
use std::sync::Arc;

use k18_keys::adapters::database::STEPS;
use mycelvion_service::local_installation::Installation;
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_store::{Access, Database, Session, SignIn};
use mycelvion_wire::Id;

/// An empty database, and the directory of the unit that uses it.
pub struct TestDatabase {
    local: LocalDatabase,
    /// Where the unit keeps its state.
    pub directory: PathBuf,
}

impl TestDatabase {
    /// Creates both.
    pub async fn new() -> Self {
        let directory = Id::generate();
        let directory = PathBuf::from(env!("CARGO_TARGET_TMPDIR")).join(directory.as_str());
        fs::create_dir(&directory).unwrap();
        Self {
            local: LocalDatabase::new("k18").await.unwrap(),
            directory,
        }
    }

    /// Returns how the unit signs in.
    pub fn sign_in(&self) -> SignIn {
        self.local.sign_in()
    }

    /// Returns the access of the unit, or one that a test has changed.
    pub async fn access(&self, sign_in: SignIn) -> Arc<Access> {
        self.local.access(sign_in).await.unwrap()
    }

    /// Opens the tables as an instance of the unit does.
    pub async fn tables(&self) -> Database {
        let access = self.access(self.sign_in()).await;
        Database::open(access, &STEPS).await.unwrap()
    }

    /// Opens a connection beside those of the unit.
    pub async fn open(&self) -> Session {
        self.local.open().await.unwrap()
    }

    /// Makes a copy of the database and of what the key store for development keeps.
    pub async fn back_up(&self) {
        self.local.back_up().await.unwrap();
        fs::copy(self.keys(), self.keys().with_extension("copy")).unwrap();
    }

    /// Puts both copies back.
    pub async fn put_back(&self) {
        self.local.put_back().await.unwrap();
        fs::copy(self.keys().with_extension("copy"), self.keys()).unwrap();
    }

    /// Returns the file of the key store for development.
    pub fn keys(&self) -> PathBuf {
        self.directory.join("keys.json")
    }

    /// Ends all connections and lets nobody in, as during an outage of the server.
    pub async fn lock_out(&self) {
        self.local.lock_out().await.unwrap();
    }

    /// Ends the outage.
    pub async fn let_in(&self) {
        self.local.let_in().await.unwrap();
    }

    /// Returns an installation with the authority that the server trusts.
    pub fn installation(&self) -> Installation {
        self.local.installation()
    }

    /// Returns the settings with which the unit finds the database and its directory. Every start
    /// finds what the one before has left there.
    pub fn settings(&self) -> Vec<(&'static str, String)> {
        let mut settings = self.local.settings(&self.directory).unwrap();
        let directory = self.directory.to_str().unwrap().to_owned();
        settings.push(("STATE_DIR", directory));
        settings
    }
}
