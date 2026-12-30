//! A facade for which everything around it is away.

use std::future::ready;
use std::sync::Arc;

use k18_keys::api::RULES;
use k18_keys::domain::Refusal;
use k18_keys::domain::admission::Halts;
use k18_keys::domain::evidence::Evidence;
use k18_keys::domain::facade::{Facade, Ports};
use k18_keys::domain::journal::{Chain, Journal, JournalRef, Record, Written};
use k18_keys::domain::keys::{KeyTable, KeyVersion, Kind, Published};
use k18_keys::domain::rules::Rules;
use k18_keys::domain::sections::{Section, Sections};
use k18_keys::domain::store::{Created, Input, KeyStore};
use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::Problem;
use mycelvion_jose_pq::SignatureSet;
use mycelvion_wire::{EvidenceRef, Id, KeyRef, Timestamp};
use zeroize::Zeroizing;

/// Stands where nothing answers.
struct Away;

/// Returns a facade that has only its rules.
pub fn facade() -> Arc<Facade> {
    let ports = Ports {
        table: Arc::new(Away),
        store: Arc::new(Away),
        journal: Arc::new(Away),
        sections: Arc::new(Away),
        evidence: Arc::new(Away),
        halts: Arc::new(Away),
    };
    Arc::new(Facade::new(Rules::parse(RULES).unwrap(), ports))
}

fn no_database<T: Send + 'static>() -> Pending<'static, Result<T, Refusal>> {
    Box::pin(ready(Err(Refusal::Journal("it is away".into()))))
}

fn no_store<T: Send + 'static>() -> Pending<'static, Result<T, Refusal>> {
    Box::pin(ready(Err(Refusal::Store("it is away".into()))))
}

impl Halts for Away {
    fn check(&self, _: &Call) -> Result<(), Problem> {
        Ok(())
    }

    fn halted_keys(&self) -> Vec<String> {
        Vec::new()
    }
}

impl Journal for Away {
    fn write(&self, _: Record) -> Pending<'_, Result<JournalRef, Refusal>> {
        no_database()
    }
}

impl KeyTable for Away {
    fn outage(&self) -> Option<String> {
        Some("it is away".to_owned())
    }

    fn version<'a>(&'a self, _: &'a KeyRef) -> Pending<'a, Result<Option<KeyVersion>, Refusal>> {
        no_database()
    }

    fn current<'a>(
        &'a self,
        _: &'a str,
        _: Timestamp,
    ) -> Pending<'a, Result<Option<KeyVersion>, Refusal>> {
        no_database()
    }

    fn newest<'a>(&'a self, _: &'a str) -> Pending<'a, Result<Option<KeyVersion>, Refusal>> {
        no_database()
    }

    fn published<'a>(&'a self, _: Published<'a>) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>> {
        no_database()
    }

    fn add<'a>(&'a self, _: &'a KeyVersion) -> Pending<'a, Result<bool, Refusal>> {
        no_database()
    }

    fn due<'a>(
        &'a self,
        _: &'a [(&'a str, Timestamp)],
    ) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>> {
        no_database()
    }

    fn lock<'a>(&'a self, _: &'a KeyRef, _: Timestamp) -> Pending<'a, Result<(), Refusal>> {
        no_database()
    }

    fn keeps_house(&self) -> Pending<'_, Result<bool, Refusal>> {
        no_database()
    }
}

impl Sections for Away {
    fn due(&self, _: Timestamp) -> Pending<'_, Result<Vec<Chain>, Refusal>> {
        no_database()
    }

    fn entries<'a>(&'a self, _: &'a Chain) -> Pending<'a, Result<Vec<Written>, Refusal>> {
        no_database()
    }

    fn add<'a>(&'a self, _: &'a Section) -> Pending<'a, Result<(), Refusal>> {
        no_database()
    }

    fn waiting(&self) -> Pending<'_, Result<Vec<Section>, Refusal>> {
        no_database()
    }

    fn signed<'a>(&'a self, _: &'a Id, _: &'a SignatureSet) -> Pending<'a, Result<(), Refusal>> {
        no_database()
    }

    fn taken_over<'a>(&'a self, _: &'a Id, _: &'a EvidenceRef) -> Pending<'a, Result<(), Refusal>> {
        no_database()
    }

    fn oldest(&self) -> Pending<'_, Result<Option<Timestamp>, Refusal>> {
        no_database()
    }

    fn remove(&self, _: Timestamp) -> Pending<'_, Result<u64, Refusal>> {
        no_database()
    }
}

impl Evidence for Away {
    fn take_over<'a>(&'a self, _: &'a Section) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        Box::pin(ready(Err(Refusal::Evidence("it is away".to_owned()))))
    }
}

impl KeyStore for Away {
    fn name(&self) -> &'static str {
        "test"
    }

    fn check(&self) -> Pending<'_, Result<(), Refusal>> {
        no_store()
    }

    fn create<'a>(&'a self, _: &'a KeyRef, _: Kind) -> Pending<'a, Result<Created, Refusal>> {
        no_store()
    }

    fn sign<'a>(
        &'a self,
        _: &'a KeyVersion,
        _: &'a Input,
    ) -> Pending<'a, Result<Vec<u8>, Refusal>> {
        no_store()
    }

    fn wrap<'a>(
        &'a self,
        _: &'a KeyVersion,
        _: &'a [u8],
        _: &'a [u8],
    ) -> Pending<'a, Result<Vec<u8>, Refusal>> {
        no_store()
    }

    fn open<'a>(
        &'a self,
        _: &'a KeyVersion,
        _: &'a [u8],
        _: &'a [u8],
    ) -> Pending<'a, Result<Zeroizing<Vec<u8>>, Refusal>> {
        no_store()
    }
}
