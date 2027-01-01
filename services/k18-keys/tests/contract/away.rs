//! A facade for which everything around it is away.

use std::future::ready;
use std::sync::Arc;
use std::time::Duration;

use k18_keys::api::{ERRORS, RULES};
use k18_keys::domain::Refusal;
use k18_keys::domain::admission::Halts;
use k18_keys::domain::comparison::{Look, Mark};
use k18_keys::domain::destruction::{Destruction, Destructions, LegalHolds, Subject};
use k18_keys::domain::destruction_list::{DestructionList, Found, Proven, Returned};
use k18_keys::domain::evidence::Evidence;
use k18_keys::domain::facade::{Facade, Ports};
use k18_keys::domain::journal::{Chain, Journal, JournalRef, Record, Written};
use k18_keys::domain::keys::{KeyTable, KeyVersion, Kind, Published};
use k18_keys::domain::lock_list::{Lock, LockList};
use k18_keys::domain::rules::Rules;
use k18_keys::domain::sections::{Loss, Missed, Proven as Taken, Section, Sections};
use k18_keys::domain::signatures::{Entry, Signatures};
use k18_keys::domain::store::{Created, Input, KeyStore};
use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Catalogue, Problem};
use mycelvion_jose_pq::SignatureSet;
use mycelvion_wire::{EvidenceRef, Hash, Id, KeyRef, Timestamp};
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
        signatures: Arc::new(Away),
        destructions: Arc::new(Away),
        list: Arc::new(Away),
        locks: Arc::new(Away),
        evidence: Arc::new(Away),
        halts: Arc::new(Away),
        holds: Arc::new(Away),
        numbers: Box::new(|| 1),
    };
    let rules = Rules::parse(RULES).unwrap();
    Arc::new(Facade::new(rules, Duration::ZERO, ports))
}

fn no_database<T: Send + 'static>() -> Pending<'static, Result<T, Refusal>> {
    Box::pin(ready(Err(Refusal::Journal("it is away".into()))))
}

fn no_evidence<T: Send + 'static>() -> Pending<'static, Result<T, Refusal>> {
    Box::pin(ready(Err(Refusal::Evidence("it is away".to_owned()))))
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

impl Signatures for Away {
    fn find<'a>(&'a self, _: &'a [&'a Hash]) -> Pending<'a, Result<Option<Entry>, Refusal>> {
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

    fn add<'a>(&'a self, _: &'a KeyVersion, _: u32) -> Pending<'a, Result<bool, Refusal>> {
        no_database()
    }

    fn due<'a>(
        &'a self,
        _: &'a [(&'a str, Timestamp)],
    ) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>> {
        no_database()
    }

    fn left<'a>(&'a self, _: &'a str) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>> {
        no_database()
    }

    fn all<'a>(&'a self, _: &'a str) -> Pending<'a, Result<Vec<KeyRef>, Refusal>> {
        no_database()
    }

    fn highest(&self) -> Pending<'_, Result<Option<KeyRef>, Refusal>> {
        no_database()
    }

    fn expired<'a>(
        &'a self,
        _: &'a [(&'a str, Timestamp)],
    ) -> Pending<'a, Result<Vec<KeyVersion>, Refusal>> {
        no_database()
    }

    fn lock<'a>(&'a self, _: &'a KeyRef, _: Timestamp) -> Pending<'a, Result<(), Refusal>> {
        no_database()
    }

    fn has_begun<'a>(&'a self, _: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>> {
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

    fn missed<'a>(&'a self, _: &'a [Taken]) -> Pending<'a, Result<Vec<Missed>, Refusal>> {
        no_database()
    }

    fn adopt<'a>(&'a self, _: &'a Taken) -> Pending<'a, Result<(), Refusal>> {
        no_database()
    }

    fn give_up<'a>(&'a self, _: &'a Loss, _: &'a EvidenceRef) -> Pending<'a, Result<(), Refusal>> {
        no_database()
    }

    fn remove(&self, _: Timestamp) -> Pending<'_, Result<u64, Refusal>> {
        no_database()
    }
}

impl Destructions for Away {
    fn find<'a>(&'a self, _: &'a Id) -> Pending<'a, Result<Option<Destruction>, Refusal>> {
        no_database()
    }

    fn asked<'a>(
        &'a self,
        _: &'a Subject,
        _: &'a Id,
    ) -> Pending<'a, Result<Option<Destruction>, Refusal>> {
        no_database()
    }

    fn newest<'a>(
        &'a self,
        _: &'a [Subject],
        _: &'a KeyRef,
    ) -> Pending<'a, Result<Option<Destruction>, Refusal>> {
        no_database()
    }

    fn begin<'a>(&'a self, _: &'a Destruction) -> Pending<'a, Result<(), Refusal>> {
        no_database()
    }

    fn executed<'a>(
        &'a self,
        _: &'a Id,
        _: Timestamp,
        _: Timestamp,
    ) -> Pending<'a, Result<Destruction, Refusal>> {
        no_database()
    }

    fn signed<'a>(
        &'a self,
        _: &'a Id,
        _: &'a SignatureSet,
    ) -> Pending<'a, Result<Destruction, Refusal>> {
        no_database()
    }

    fn proven<'a>(
        &'a self,
        _: &'a Id,
        _: &'a EvidenceRef,
    ) -> Pending<'a, Result<Destruction, Refusal>> {
        no_database()
    }

    fn unfinished(&self, _: Timestamp) -> Pending<'_, Result<Vec<Destruction>, Refusal>> {
        no_database()
    }
}

impl DestructionList for Away {
    fn look(&self) -> Pending<'_, Result<Look, Refusal>> {
        no_database()
    }

    fn keep<'a>(
        &'a self,
        _: &'a Look,
        _: &'a [Proven],
    ) -> Pending<'a, Result<Option<Mark>, Refusal>> {
        no_database()
    }

    fn work_on<'a>(&'a self, _: &'a Mark) -> Pending<'a, Result<Option<Mark>, Refusal>> {
        no_database()
    }

    fn found<'a>(&'a self, _: &'a [Proven]) -> Pending<'a, Result<Vec<Returned>, Refusal>> {
        no_database()
    }

    fn returned(&self) -> Pending<'_, Result<Vec<Returned>, Refusal>> {
        no_database()
    }

    fn knows<'a>(&'a self, _: &'a Id) -> Pending<'a, Result<bool, Refusal>> {
        no_database()
    }

    fn is_ended<'a>(&'a self, _: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>> {
        no_database()
    }

    fn ended_until<'a>(&'a self, _: &'a str) -> Pending<'a, Result<Option<u32>, Refusal>> {
        no_database()
    }
}

impl LockList for Away {
    fn add<'a>(&'a self, _: &'a [Hash]) -> Pending<'a, Result<(), Refusal>> {
        no_database()
    }

    fn returned<'a>(&'a self, _: &'a [Hash]) -> Pending<'a, Result<Vec<KeyRef>, Refusal>> {
        no_database()
    }

    fn unproven(&self) -> Pending<'_, Result<Vec<Lock>, Refusal>> {
        no_database()
    }

    fn has<'a>(&'a self, _: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>> {
        no_database()
    }
}

impl LegalHolds for Away {
    fn holders<'a>(&'a self, _: &'a Call, _: &'a str) -> Pending<'a, Result<Vec<String>, Refusal>> {
        let catalogue = Catalogue::load("k18", ERRORS).unwrap();
        let away = catalogue.problem("halted.provider");
        Box::pin(ready(Err(Refusal::Problem(away))))
    }
}

impl Evidence for Away {
    fn take_over<'a>(&'a self, _: &'a Section) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        no_evidence()
    }

    fn sections(&self, _: Option<Timestamp>) -> Pending<'_, Result<Vec<Taken>, Refusal>> {
        no_evidence()
    }

    fn lost<'a>(&'a self, _: &'a Loss) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        no_evidence()
    }

    fn losses(
        &self,
        _: Option<Timestamp>,
    ) -> Pending<'_, Result<Vec<(Loss, EvidenceRef)>, Refusal>> {
        no_evidence()
    }

    fn destroyed<'a>(
        &'a self,
        _: &'a Destruction,
        _: &'a [KeyRef],
    ) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        no_evidence()
    }

    fn destructions(&self, _: Option<Timestamp>) -> Pending<'_, Result<Found, Refusal>> {
        no_evidence()
    }

    fn locked<'a>(&'a self, _: &'a Lock) -> Pending<'a, Result<EvidenceRef, Refusal>> {
        no_evidence()
    }

    fn locks(&self, _: Option<Timestamp>) -> Pending<'_, Result<Vec<Hash>, Refusal>> {
        no_evidence()
    }
}

impl KeyStore for Away {
    fn name(&self) -> &'static str {
        "test"
    }

    fn check(&self) -> Pending<'_, Result<(), Refusal>> {
        no_store()
    }

    fn has<'a>(&'a self, _: &'a KeyRef) -> Pending<'a, Result<bool, Refusal>> {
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

    fn destroy<'a>(&'a self, _: &'a KeyVersion) -> Pending<'a, Result<(), Refusal>> {
        no_store()
    }
}
