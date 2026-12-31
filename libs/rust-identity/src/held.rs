//! The certificate of this component with its key: requested, read, and kept over a restart of the
//! process (K22 LLD 3). The state file belongs on a memory file system that only this unit can
//! read; it never leaves the machine.

use std::fs::{self, OpenOptions};
use std::io::Write as _;
#[cfg(unix)]
use std::os::unix::fs::OpenOptionsExt as _;
use std::path::Path;
use std::sync::Arc;
use std::time::Duration;

use mycelvion_wire::Timestamp;
use rcgen::string::Ia5String;
use rcgen::{CertificateParams, DistinguishedName, KeyPair, PKCS_ML_DSA_65, SanType};
use rustls::pki_types::pem::PemObject;
use rustls::pki_types::{CertificateDer, PrivatePkcs8KeyDer};
use rustls::sign::CertifiedKey;
use time::OffsetDateTime;
use zeroize::Zeroizing;

use crate::anchors::{Anchors, Moment, Usage};
use crate::authority::{Issued, Issuer};
use crate::certificate::Certificate;
use crate::tls::provider;
use crate::{Name, Refusal};

/// A certificate of this component with its private key.
pub(crate) struct Held {
    pub(crate) certified: Arc<CertifiedKey>,
    pub(crate) serial: Vec<u8>,
    not_before: OffsetDateTime,
    not_after: OffsetDateTime,
}

impl Held {
    /// Gets a certificate for a new key, and returns it with its text for the state file. The key
    /// is created here and never leaves the unit.
    pub(crate) async fn request(
        name: &Name,
        issuer: &dyn Issuer,
    ) -> Result<(Self, Zeroizing<String>), Refusal> {
        let key = KeyPair::generate_for(&PKCS_ML_DSA_65).map_err(|error| unusable(&error))?;
        let answer = issuer.issue(&request_for(name, &key)?).await?;
        let text = state_text(&key, &answer);
        let held = Self::read(&text, name)
            .map_err(|error| Refusal::Authority(format!("unusable answer: {error}")))?;
        Ok((held, text))
    }

    /// Reads key and certificates and checks that they belong together and to a name.
    fn read(text: &str, name: &Name) -> Result<Self, Refusal> {
        let unreadable = |_| Refusal::Own("key or certificate cannot be read".to_owned());
        let key = PrivatePkcs8KeyDer::from_pem_slice(text.as_bytes()).map_err(unreadable)?;
        let chain: Vec<CertificateDer<'static>> = CertificateDer::pem_slice_iter(text.as_bytes())
            .collect::<Result<_, _>>()
            .map_err(unreadable)?;
        let Some(first) = chain.first() else {
            return Err(Refusal::Own("certificate is missing".to_owned()));
        };
        let leaf = Certificate::read(first)?;
        if leaf.name.as_ref() != Ok(name) {
            return Err(Refusal::Own("certificate for another name".to_owned()));
        }
        // This compares the key with the one in the certificate, which `read` accepts only when it
        // is of ML-DSA-65.
        let certified = CertifiedKey::from_der(chain, key.into(), &provider())
            .map_err(|error| Refusal::Own(format!("key does not fit: {error}")))?;
        Ok(Self {
            certified: Arc::new(certified),
            serial: leaf.serial,
            not_before: leaf.not_before,
            not_after: leaf.not_after,
        })
    }

    /// Uses the kept certificate if it is still valid in the current trust.
    pub(crate) fn restore(path: &Path, name: &Name, anchors: &Anchors) -> Result<Self, Refusal> {
        let kept = |error: String| Refusal::Own(format!("kept certificate: {error}"));
        let text = fs::read_to_string(path)
            .map(Zeroizing::new)
            .map_err(|error| kept(error.to_string()))?;
        let held = Self::read(&text, name).map_err(|error| kept(error.to_string()))?;
        if held.has_expired() {
            return Err(kept(format!("ended at {}", held.end())));
        }
        anchors
            .identify(&held.certified.cert, Usage::Client, Moment::now())
            .map_err(|error| kept(error.to_string()))?;
        Ok(held)
    }

    /// Returns the time until two thirds of the certificate's life have passed.
    pub(crate) fn until_renewal(&self) -> Duration {
        let renewal = self.not_before + (self.not_after - self.not_before) * 2 / 3;
        Duration::try_from(renewal - OffsetDateTime::now_utc()).unwrap_or(Duration::ZERO)
    }

    pub(crate) fn has_expired(&self) -> bool {
        self.not_after <= OffsetDateTime::now_utc()
    }

    pub(crate) fn end(&self) -> Timestamp {
        Timestamp::at(self.not_after)
    }
}

/// Writes key and certificates to the state file. The file is replaced as a whole, so a crash
/// leaves either the old or the new state.
pub(crate) fn keep(path: &Path, text: &str) -> Result<(), Refusal> {
    let draft = path.with_extension("draft");
    let mut options = OpenOptions::new();
    options.write(true).create_new(true);
    #[cfg(unix)]
    options.mode(0o600);
    // A crash may have left a draft. If it cannot be removed, creating the new one fails below.
    let _ = fs::remove_file(&draft);
    options
        .open(&draft)
        .and_then(|mut file| file.write_all(text.as_bytes()))
        .and_then(|()| fs::rename(&draft, path))
        .map_err(|error| Refusal::Own(format!("keep certificate: {error}")))
}

/// Returns the certificate request of a component in PEM.
pub(crate) fn request_for(name: &Name, key: &KeyPair) -> Result<String, Refusal> {
    let uri = Ia5String::try_from(name.to_string()).map_err(|error| unusable(&error))?;
    let mut params = CertificateParams::default();
    params.distinguished_name = DistinguishedName::new();
    params.subject_alt_names = vec![SanType::URI(uri)];
    params
        .serialize_request(key)
        .and_then(|request| request.pem())
        .map_err(|error| unusable(&error))
}

/// Returns key and certificates as one PEM text, the leaf first among the certificates.
fn state_text(key: &KeyPair, issued: &Issued) -> Zeroizing<String> {
    let mut text = Zeroizing::new(key.serialize_pem());
    for certificate in std::iter::once(&issued.certificate).chain(&issued.chain) {
        text.push('\n');
        text.push_str(certificate);
    }
    text
}

fn unusable(error: &rcgen::Error) -> Refusal {
    Refusal::Own(format!("certificate request: {error}"))
}
