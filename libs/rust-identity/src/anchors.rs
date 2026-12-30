//! The authorities of an installation, and the check of a presented chain against them.

use std::cell::Cell;
use std::fmt;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Instant;

use rustls::pki_types::{CertificateDer, TrustAnchor, UnixTime};
use time::OffsetDateTime;
use webpki::{Cert, EndEntityCert, KeyUsage, VerifiedPath, spki_for_anchor};

use crate::bundle::{Bundle, SignedBundle};
use crate::certificate::Certificate;
use crate::refusal::excerpt;
use crate::{BundleKey, Name, Refusal};

/// What a peer uses its certificate for.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Usage {
    /// The peer opened the connection.
    Client,
    /// The peer accepted the connection.
    Server,
}

/// One point in time, on the calendar and on the clock that never goes back.
#[derive(Debug, Clone, Copy)]
pub(crate) struct Moment {
    pub(crate) calendar: OffsetDateTime,
    pub(crate) steady: Instant,
}

impl Moment {
    pub(crate) fn now() -> Self {
        Self {
            calendar: OffsetDateTime::now_utc(),
            steady: Instant::now(),
        }
    }
}

/// The authorities of one installation, from the newest verified bundle.
pub(crate) struct Anchors {
    installation: String,
    key: BundleKey,
    current: Mutex<(Arc<Bundle>, Instant)>,
}

impl fmt::Debug for Anchors {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(formatter, "Anchors({})", self.installation)
    }
}

impl Anchors {
    /// Starts with a published bundle, which must be signed with the key installed out of band.
    pub(crate) fn new(
        installation: &str,
        key: BundleKey,
        first: &SignedBundle,
    ) -> Result<Self, Refusal> {
        let bundle = first.verify(installation, &key)?;
        Ok(Self {
            installation: installation.to_owned(),
            key,
            current: Mutex::new((Arc::new(bundle), Instant::now())),
        })
    }

    /// Takes over a newer bundle. An older version than the current one is refused.
    pub(crate) fn replace(&self, signed: &SignedBundle) -> Result<(), Refusal> {
        let bundle = signed.verify(&self.installation, &self.key)?;
        let mut current = self.lock();
        if bundle.version < current.0.version {
            return Err(Refusal::Bundle(format!(
                "version {} after version {}",
                bundle.version, current.0.version
            )));
        }
        *current = (Arc::new(bundle), Instant::now());
        Ok(())
    }

    /// Returns the bundle in use.
    pub(crate) fn bundle(&self) -> Arc<Bundle> {
        Arc::clone(&self.lock().0)
    }

    /// Returns when the bundle in use was loaded.
    pub(crate) fn loaded(&self) -> Instant {
        self.lock().1
    }

    fn lock(&self) -> MutexGuard<'_, (Arc<Bundle>, Instant)> {
        self.current.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Verifies chain, usage and name of a presented certificate, but not its revocation, and
    /// returns the certificate with its name.
    pub(crate) fn identify(
        &self,
        presented: &[CertificateDer<'_>],
        usage: Usage,
        now: Moment,
    ) -> Result<(Name, Certificate), Refusal> {
        let read: Vec<Certificate> = presented
            .iter()
            .map(Certificate::read)
            .collect::<Result<_, _>>()?;
        check_chain(&self.bundle(), presented, &read, usage, now)?;
        let Some(leaf) = read.into_iter().next() else {
            return Err(Refusal::Untrusted("no certificate".to_owned()));
        };
        let name = leaf
            .name
            .clone()
            .map_err(|error| Refusal::Untrusted(error.to_string()))?;
        if name.installation() != self.installation {
            return Err(Refusal::Untrusted(format!(
                "component of installation {}",
                excerpt(name.installation())
            )));
        }
        Ok((name, leaf))
    }
}

/// Verifies signatures, validity, usage and algorithms from the first certificate up to an anchor.
fn check_chain(
    bundle: &Bundle,
    presented: &[CertificateDer<'_>],
    read: &[Certificate],
    usage: Usage,
    now: Moment,
) -> Result<(), Refusal> {
    let untrusted = |error: webpki::Error| Refusal::Untrusted(error.to_string());
    let Some((first, others)) = presented.split_first() else {
        return Err(Refusal::Untrusted("no certificate".to_owned()));
    };
    let anchors: Vec<TrustAnchor<'_>> = bundle
        .anchors
        .iter()
        .filter(|authority| authority.certificate.is_valid_at(now.calendar))
        .map(|authority| authority.anchor.clone())
        .collect();
    let own = bundle.intermediates.iter().map(|authority| &authority.der);
    let intermediates: Vec<CertificateDer<'_>> = own.chain(others).cloned().collect();
    // A key stays refused after one of its certificates was withdrawn, also if another certificate
    // names it.
    let known = bundle.authorities().map(|authority| &authority.certificate);
    let withdrawn: Vec<&[u8]> = known
        .chain(read)
        .filter(|certificate| bundle.is_withdrawn(certificate))
        .map(|certificate| certificate.key_info.as_slice())
        .collect();
    let is_withdrawn = Cell::new(false);
    let check_path = |path: &VerifiedPath<'_>| {
        if keys_of(path)
            .iter()
            .any(|key| withdrawn.contains(&key.as_slice()))
        {
            is_withdrawn.set(true);
            return Err(webpki::Error::CertRevoked);
        }
        Ok(())
    };
    let leaf = EndEntityCert::try_from(first).map_err(untrusted)?;
    let outcome = leaf.verify_for_usage(
        &[webpki::aws_lc_rs::ML_DSA_65],
        &anchors,
        &intermediates,
        unix_time(now.calendar),
        match usage {
            Usage::Client => KeyUsage::client_auth(),
            Usage::Server => KeyUsage::server_auth(),
        },
        None,
        Some(&check_path),
    );
    match outcome {
        Ok(_) => Ok(()),
        Err(_) if is_withdrawn.get() => Err(Refusal::Revoked),
        Err(error) => Err(untrusted(error)),
    }
}

/// Returns the subject public key info of every certificate in a path.
fn keys_of(path: &VerifiedPath<'_>) -> Vec<Vec<u8>> {
    let leaf = path.end_entity().subject_public_key_info();
    let between = path
        .intermediate_certificates()
        .map(Cert::subject_public_key_info);
    std::iter::once(leaf)
        .chain(between)
        .chain([spki_for_anchor(path.anchor())])
        .map(|info| info.to_vec())
        .collect()
}

/// Converts a time for the chain check. A time before 1970 becomes 1970, when no certificate of
/// Mycelvion is valid.
fn unix_time(time: OffsetDateTime) -> UnixTime {
    let seconds = u64::try_from(time.unix_timestamp()).unwrap_or(0);
    UnixTime::since_unix_epoch(std::time::Duration::from_secs(seconds))
}
