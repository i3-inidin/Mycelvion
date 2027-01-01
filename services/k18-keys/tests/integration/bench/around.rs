//! What is around the facade in a test. Every part does its work until the test lets it fail.

use std::future::ready;
use std::sync::{Arc, Mutex};

use k18_keys::adapters::database::Entries;
use k18_keys::adapters::test_store::TestStore;
use k18_keys::api::ERRORS;
use k18_keys::domain::Refusal;
use k18_keys::domain::admission::Halts;
use k18_keys::domain::destruction::{Destruction, LegalHolds};
use k18_keys::domain::destruction_list::{Found, Proven, hash};
use k18_keys::domain::evidence::Evidence;
use k18_keys::domain::journal::{Journal, JournalRef, Record};
use k18_keys::domain::keys::{KeyVersion, Kind};
use k18_keys::domain::lock_list::Lock;
use k18_keys::domain::sections::{Loss, Proven as Known, Section};
use k18_keys::domain::store::{Created, Input, KeyStore};
use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Catalogue, Problem};
use mycelvion_service::local_installation::catalogue;
use mycelvion_wire::{EvidenceRef, Hash, Id, KeyRef, Timestamp};
use tokio::sync::Barrier;
use zeroize::Zeroizing;

use crate::stores::file;

/// The journal of the database, as long as it takes entries.
pub struct Limited {
    entries: Entries,
    /// The entries that it still takes.
    pub left: Mutex<u32>,
}

impl Limited {
    /// Lets the journal take everything at first.
    pub fn new(entries: Entries) -> Self {
        let left = Mutex::new(u32::MAX);
        Self { entries, left }
    }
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
pub struct Counted {
    store: TestStore,
    /// Another one, which has no keys at first.
    other: TestStore,
    /// Set while the other one answers in its place.
    pub is_other: Mutex<bool>,
    lacks: Option<Kind>,
    /// How often a key was used.
    pub uses: Mutex<u32>,
    /// Set while it destroys nothing.
    pub is_stuck: Mutex<bool>,
    /// Where it waits for another one before it creates a key.
    pub gate: Mutex<Option<Arc<Barrier>>>,
}

impl Counted {
    /// Counts the uses of a store.
    pub fn new(store: TestStore, lacks: Option<Kind>) -> Self {
        Self {
            store,
            other: TestStore::open(file()).unwrap(),
            is_other: Mutex::default(),
            lacks,
            uses: Mutex::default(),
            is_stuck: Mutex::default(),
            gate: Mutex::default(),
        }
    }

    /// Returns the store that answers now.
    fn reached(&self) -> &TestStore {
        if *self.is_other.lock().unwrap() {
            &self.other
        } else {
            &self.store
        }
    }

    fn count(&self) {
        *self.uses.lock().unwrap() += 1;
    }
}

impl KeyStore for Counted {
    fn name(&self) -> &'static str {
        self.reached().name()
    }

    fn check(&self) -> Pending<'_, Result<(), Refusal>> {
        self.reached().check()
    }

    fn has<'a>(&'a self, version: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>> {
        self.reached().has(version)
    }

    fn create<'a>(
        &'a self,
        version: &'a KeyRef,
        kind: Kind,
    ) -> Pending<'a, Result<Created, Refusal>> {
        if self.lacks == Some(kind) {
            return Box::pin(ready(Err(Refusal::Store("it has no such keys".into()))));
        }
        let gate = self.gate.lock().unwrap().clone();
        let created = self.reached().create(version, kind);
        Box::pin(async move {
            if let Some(gate) = gate {
                gate.wait().await;
            }
            created.await
        })
    }

    fn sign<'a>(
        &'a self,
        key: &'a KeyVersion,
        input: &'a Input,
    ) -> Pending<'a, Result<Vec<u8>, Refusal>> {
        self.count();
        self.reached().sign(key, input)
    }

    fn wrap<'a>(
        &'a self,
        key: &'a KeyVersion,
        data_key: &'a [u8],
        context: &'a [u8],
    ) -> Pending<'a, Result<Vec<u8>, Refusal>> {
        self.count();
        self.reached().wrap(key, data_key, context)
    }

    fn open<'a>(
        &'a self,
        key: &'a KeyVersion,
        wrapped: &'a [u8],
        context: &'a [u8],
    ) -> Pending<'a, Result<Zeroizing<Vec<u8>>, Refusal>> {
        self.reached().open(key, wrapped, context)
    }

    fn destroy<'a>(&'a self, key: &'a KeyVersion) -> Pending<'a, Result<(), Refusal>> {
        if *self.is_stuck.lock().unwrap() {
            return Box::pin(ready(Err(Refusal::Store("it does not answer".into()))));
        }
        self.reached().destroy(key)
    }
}

/// Takes entries as K13 does.
#[derive(Default)]
pub struct Taken {
    /// Set while it takes nothing.
    pub is_away: Mutex<bool>,
    /// The sections that it has.
    pub sections: Mutex<Vec<Section>>,
    /// The losses that it has.
    pub lost: Mutex<Vec<Loss>>,
    /// The destructions that it has.
    pub destroyed: Mutex<Vec<Destruction>>,
    /// What it says about them.
    pub proven: Mutex<Vec<Proven>>,
    /// The locks that it has.
    pub locked: Mutex<Vec<Lock>>,
    /// Since when it was asked for destructions the last time.
    pub since: Mutex<Option<Timestamp>>,
    /// The certificates of which it does not know what was destroyed.
    pub nameless: Mutex<Vec<Id>>,
}

impl Taken {
    /// Reports whether it answers, and with nothing that K18 cannot use.
    pub fn answers(&self) -> bool {
        !*self.is_away.lock().unwrap() && self.nameless.lock().unwrap().is_empty()
    }

    /// Adds an entry and returns its place.
    fn add<T: Clone>(
        &self,
        entries: &Mutex<Vec<T>>,
        entry: &T,
        hash: Hash,
    ) -> Result<EvidenceRef, Refusal> {
        if *self.is_away.lock().unwrap() {
            return Err(Refusal::Evidence("k13 is away".to_owned()));
        }
        let mut entries = entries.lock().unwrap();
        entries.push(entry.clone());
        let sequence = u64::try_from(entries.len()).unwrap();
        Ok(EvidenceRef { sequence, hash })
    }

    /// Returns what it has of a kind with the places, unless it is away.
    fn list<T: Clone>(
        &self,
        entries: &Mutex<Vec<T>>,
        hash: impl Fn(&T) -> Hash,
    ) -> Result<Vec<(T, EvidenceRef)>, Refusal> {
        if *self.is_away.lock().unwrap() {
            return Err(Refusal::Problem(problem("halted.provider")));
        }
        let entries = entries.lock().unwrap();
        let places = (1..).zip(entries.iter()).map(|(sequence, entry)| {
            let hash = hash(entry);
            (entry.clone(), EvidenceRef { sequence, hash })
        });
        Ok(places.collect())
    }
}

/// Returns the hash that stands for a loss here.
fn hash_of(loss: &Loss) -> Hash {
    Hash::sha256(loss.instance.as_bytes())
}

impl Evidence for Taken {
    fn take_over<'a>(&'a self, section: &'a Section) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        let beginning = |section: &Section| {
            let content = &section.content;
            (content.instance.clone(), content.from)
        };
        let sections = self.sections.lock().unwrap().clone();
        let same = |one: &&Section| beginning(one) == beginning(section);
        let known = sections.iter().find(same);
        if known.is_some_and(|one| one.id != section.id) {
            let other = catalogue("k13").unwrap().problem("conflict.idempotency");
            return Box::pin(ready(Err(Refusal::Problem(other))));
        }
        let hash = section.content.last_hash.clone();
        Box::pin(ready(self.add(&self.sections, section, hash)))
    }

    fn sections(&self, since: Option<Timestamp>) -> Pending<'_, Result<Vec<Known>, Refusal>> {
        let sections = self.list(&self.sections, |section| section.content.last_hash.clone());
        let sections: Result<Vec<Known>, _> = sections.map(|sections| {
            let asked = |section: &Section| since.is_none_or(|since| section.time >= since);
            let sections = sections.into_iter().filter(|(section, _)| asked(section));
            let known = sections.map(|(section, place)| Known {
                content: section.content,
                place,
            });
            known.collect()
        });
        Box::pin(ready(sections))
    }

    fn lost<'a>(&'a self, loss: &'a Loss) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        Box::pin(ready(self.add(&self.lost, loss, hash_of(loss))))
    }

    fn losses(
        &self,
        _: Option<Timestamp>,
    ) -> Pending<'_, Result<Vec<(Loss, EvidenceRef)>, Refusal>> {
        Box::pin(ready(self.list(&self.lost, hash_of)))
    }

    fn destroyed<'a>(
        &'a self,
        destruction: &'a Destruction,
        versions: &'a [KeyRef],
    ) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        let hash = Hash::sha256(&destruction.content.statement().unwrap());
        let added = self.add(&self.destroyed, destruction, hash);
        if added.is_ok() {
            let proven = Proven::new(&destruction.content, versions);
            self.proven.lock().unwrap().push(proven);
        }
        Box::pin(ready(added))
    }

    fn destructions(&self, since: Option<Timestamp>) -> Pending<'_, Result<Found, Refusal>> {
        if *self.is_away.lock().unwrap() {
            let away = Refusal::Problem(problem("halted.provider"));
            return Box::pin(ready(Err(away)));
        }
        *self.since.lock().unwrap() = since;
        let found = Found {
            proven: self.proven.lock().unwrap().clone(),
            nameless: self.nameless.lock().unwrap().clone(),
        };
        Box::pin(ready(Ok(found)))
    }

    fn locked<'a>(&'a self, lock: &'a Lock) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        Box::pin(ready(self.add(&self.locked, lock, hash(&lock.version))))
    }

    fn locks(&self, since: Option<Timestamp>) -> Pending<'_, Result<Vec<Hash>, Refusal>> {
        if *self.is_away.lock().unwrap() {
            let away = Refusal::Problem(problem("halted.provider"));
            return Box::pin(ready(Err(away)));
        }
        let locked = self.locked.lock().unwrap();
        let asked = |lock: &&Lock| since.is_none_or(|since| lock.at >= since);
        let hashes = locked.iter().filter(asked).map(|lock| hash(&lock.version));
        Box::pin(ready(Ok(hashes.collect())))
    }
}

/// What K14 has halted.
#[derive(Default)]
pub struct Halted {
    /// Set while everything is halted.
    pub is_everything: Mutex<bool>,
    keys: Mutex<Vec<String>>,
}

impl Halted {
    /// Halts these keys and no others.
    pub fn set(&self, keys: &[&str]) {
        *self.keys.lock().unwrap() = keys.iter().map(|&key| key.to_owned()).collect();
    }
}

impl Halts for Halted {
    fn check(&self, _: &Call) -> Result<(), Problem> {
        if *self.is_everything.lock().unwrap() {
            Err(problem("halted.halt"))
        } else {
            Ok(())
        }
    }

    fn halted_keys(&self) -> Vec<String> {
        self.keys.lock().unwrap().clone()
    }
}

/// The legal holds that K17 has.
#[derive(Default)]
pub struct Held {
    /// Set while it does not answer.
    pub is_away: Mutex<bool>,
    /// The people that it was asked about.
    pub asked: Mutex<Vec<String>>,
    holders: Mutex<Vec<String>>,
}

impl Held {
    /// Keeps what these components have about everybody.
    pub fn set(&self, holders: &[&str]) {
        *self.holders.lock().unwrap() = holders.iter().map(|&name| name.to_owned()).collect();
    }
}

impl LegalHolds for Held {
    fn holders<'a>(
        &'a self,
        _: &'a Call,
        person: &'a str,
    ) -> Pending<'a, Result<Vec<String>, Refusal>> {
        self.asked.lock().unwrap().push(person.to_owned());
        let answer = if *self.is_away.lock().unwrap() {
            Err(Refusal::Problem(problem("halted.provider")))
        } else {
            Ok(self.holders.lock().unwrap().clone())
        };
        Box::pin(ready(answer))
    }
}

/// Returns a problem of K18.
fn problem(reason: &str) -> Problem {
    Catalogue::load("k18", ERRORS).unwrap().problem(reason)
}
