//! Revocation lists: reading, freshness, and what happens without a fresh list (K22 LLD 5).

use std::collections::{HashMap, HashSet};
use std::sync::{Mutex, MutexGuard, PoisonError};
use std::time::{Duration, Instant};

use aws_lc_rs::signature::{ML_DSA_65 as VERIFY_ML_DSA_65, UnparsedPublicKey};
use mycelvion_wire::Timestamp;
use time::OffsetDateTime;
use x509_parser::num_bigint::BigUint;
use x509_parser::prelude::FromDer;
use x509_parser::revocation_list::CertificateRevocationList;

use crate::Refusal;
use crate::anchors::Moment;
use crate::bundle::Bundle;
use crate::certificate::{Certificate, ListAddress, ML_DSA_65, without_zeros};

/// How long a list counts as fresh.
const LIMIT: Duration = Duration::from_hours(1);

/// The newest verified revocation list of one partition.
struct List {
    number: BigUint,
    expires: OffsetDateTime,
    /// When the load of the list began; its age counts from there.
    loaded: Instant,
    /// When the list was there.
    arrived: Instant,
    revoked: HashSet<Vec<u8>>,
    /// The serials that were checked against a fresh list, with the end of the certificate. They
    /// stay accepted while no fresh list is available, new ones do not.
    seen: HashMap<Vec<u8>, OffsetDateTime>,
}

impl List {
    /// Reads a list whose load began at a moment, and verifies that an authority of the bundle
    /// signed it.
    fn read(der: &[u8], bundle: &Bundle, begun: Moment) -> Result<Self, String> {
        let Ok(([], parsed)) = CertificateRevocationList::from_der(der) else {
            return Err("cannot be read".to_owned());
        };
        if !is_signed_by_authority(&parsed, bundle) {
            return Err("is not signed by an authority of the bundle".to_owned());
        }
        let Some(number) = parsed.crl_number() else {
            return Err("has no number".to_owned());
        };
        let expires = parsed.next_update().map(|time| time.to_datetime());
        let Some(expires) = expires.filter(|expires| *expires > begun.calendar) else {
            return Err("has expired".to_owned());
        };
        Ok(Self {
            number: number.clone(),
            expires,
            loaded: begun.steady,
            arrived: Instant::now(),
            revoked: parsed
                .iter_revoked_certificates()
                .map(|entry| without_zeros(entry.raw_serial()))
                .collect(),
            seen: HashMap::new(),
        })
    }

    /// Reports whether the list is younger than an hour and still valid.
    fn is_fresh(&self, now: Moment) -> bool {
        now.steady.duration_since(self.loaded) < LIMIT && self.expires > now.calendar
    }
}

/// Reports whether an authority of the bundle that was not withdrawn signed a list.
fn is_signed_by_authority(list: &CertificateRevocationList<'_>, bundle: &Bundle) -> bool {
    let is_expected = |algorithm: &x509_parser::x509::AlgorithmIdentifier<'_>| {
        algorithm.algorithm.to_id_string() == ML_DSA_65 && algorithm.parameters.is_none()
    };
    is_expected(&list.signature_algorithm)
        && is_expected(&list.tbs_cert_list.signature)
        && bundle.authorities().any(|authority| {
            let certificate = &authority.certificate;
            certificate.signs_lists
                && !bundle.is_withdrawn(certificate)
                && UnparsedPublicKey::new(&VERIFY_ML_DSA_65, &certificate.key)
                    .verify(list.tbs_cert_list.as_ref(), &list.signature_value.data)
                    .is_ok()
        })
}

/// The revocation lists that certificates of peers named so far.
#[derive(Default)]
pub(crate) struct Lists(Mutex<HashMap<ListAddress, List>>);

impl Lists {
    fn lock(&self) -> MutexGuard<'_, HashMap<ListAddress, List>> {
        self.0.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Returns every list in use.
    pub(crate) fn addresses(&self) -> Vec<ListAddress> {
        self.lock().keys().cloned().collect()
    }

    /// Takes over a list whose load began at a moment. One with a lower number than the current
    /// one is refused.
    pub(crate) fn replace(
        &self,
        address: &ListAddress,
        der: &[u8],
        bundle: &Bundle,
        begun: Moment,
    ) -> Result<(), Refusal> {
        let refused = |reason: &str| {
            Refusal::NoFreshList(format!(
                "{}/{} {reason}",
                address.authority, address.partition
            ))
        };
        let mut fresh = List::read(der, bundle, begun).map_err(|reason| refused(&reason))?;
        let mut lists = self.lock();
        if let Some(previous) = lists.get(address) {
            if fresh.number < previous.number {
                // A load that was already under way when the newer list arrived was only
                // overtaken by it.
                let is_overtaken = begun.steady < previous.arrived;
                return is_overtaken
                    .then_some(())
                    .ok_or_else(|| refused("went back"));
            }
            let still_valid = previous
                .seen
                .iter()
                .filter(|(_, end)| **end > begun.calendar);
            fresh.seen = still_valid
                .map(|(serial, end)| (serial.clone(), *end))
                .collect();
        }
        lists.insert(address.clone(), fresh);
        Ok(())
    }

    /// Decides about a certificate from the lists in memory.
    pub(crate) fn look_up(
        &self,
        address: &ListAddress,
        leaf: &Certificate,
        now: Moment,
    ) -> Result<(), Refusal> {
        let mut lists = self.lock();
        let Some(list) = lists.get_mut(address) else {
            return Err(Refusal::NoFreshList("not loaded yet".to_owned()));
        };
        if list.revoked.contains(&leaf.serial) {
            return Err(Refusal::Revoked);
        }
        if list.is_fresh(now) {
            list.seen.insert(leaf.serial.clone(), leaf.not_after);
            return Ok(());
        }
        if list.seen.contains_key(&leaf.serial) {
            return Ok(());
        }
        Err(Refusal::NoFreshList("the known list is too old".to_owned()))
    }

    /// Names a list that was not loaded for longer than a time, if there is one.
    pub(crate) fn outdated(&self, limit: Duration, now: Moment) -> Option<String> {
        self.lock().iter().find_map(|(address, list)| {
            let age = now.steady.duration_since(list.loaded);
            (age > limit).then(|| {
                let loaded = Timestamp::at(now.calendar - age);
                let ListAddress {
                    authority,
                    partition,
                } = address;
                format!("revocation list {authority}/{partition} was last loaded at {loaded}")
            })
        })
    }
}

#[cfg(test)]
#[cfg(feature = "local-ca")]
mod tests;
