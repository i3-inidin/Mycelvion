//! The trust bundle of K22 and its signed manifest (K22 LLD 5).

use std::collections::HashSet;

use base64::prelude::{BASE64_STANDARD, Engine as _};
use mycelvion_wire::read;
use rustls::pki_types::pem::{PemObject, SectionKind};
use rustls::pki_types::{CertificateDer, TrustAnchor};
use serde::{Deserialize, Serialize};
use webpki::anchor_from_trusted_cert;

use crate::certificate::{Certificate, digest};
use crate::refusal::excerpt;
use crate::{BundleKey, Refusal};

/// The hierarchy of the certificates of components.
pub(crate) const POST_QUANTUM: &str = "post-quantum";

/// The form of the manifest this crate reads.
pub(crate) const FORM: u32 = 1;

/// A trust bundle as K22 publishes it (`k22.certificates.v1`, Bundle). The key and the version
/// beside it in the answer are not read, because nothing protects them.
#[derive(Debug, Clone, Deserialize)]
pub struct SignedBundle {
    /// The certificates in PEM.
    pub(crate) bundle: String,
    /// The JSON text that the signature covers.
    pub(crate) manifest: String,
    /// The envelope of the signature in base64.
    pub(crate) signature: String,
}

/// The signed description of a bundle.
#[derive(Debug, Serialize, Deserialize)]
pub(crate) struct Manifest {
    #[serde(rename = "v")]
    pub(crate) form: u32,
    /// The installation.
    pub(crate) domain: String,
    pub(crate) hierarchy: String,
    pub(crate) version: u64,
    pub(crate) issued: String,
    pub(crate) anchors: Vec<Entry>,
    pub(crate) intermediates: Vec<Entry>,
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub(crate) withdrawn: Vec<Entry>,
    pub(crate) bundle_sha256: String,
}

/// Names one certificate by the SHA-256 of its DER form.
#[derive(Debug, Clone, Serialize, Deserialize)]
pub(crate) struct Entry {
    pub(crate) sha256: String,
    pub(crate) subject: String,
}

/// The certificate of an authority.
pub(crate) struct Authority {
    pub(crate) der: CertificateDer<'static>,
    pub(crate) certificate: Certificate,
    /// The form the chain check starts from.
    pub(crate) anchor: TrustAnchor<'static>,
}

/// A verified trust bundle.
pub struct Bundle {
    pub(crate) version: u64,
    pub(crate) anchors: Vec<Authority>,
    pub(crate) intermediates: Vec<Authority>,
    withdrawn: HashSet<String>,
}

impl SignedBundle {
    /// Checks a published bundle with the key installed out of band and returns its content.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Bundle`] when anything in it is not exactly what was signed for this
    /// installation.
    pub fn verify(&self, installation: &str, key: &BundleKey) -> Result<Bundle, Refusal> {
        let refused = |reason: String| Err(Refusal::Bundle(reason));
        let Ok(envelope) = BASE64_STANDARD.decode(&self.signature) else {
            return refused("envelope is not base64".to_owned());
        };
        key.verify(&envelope, self.manifest.as_bytes())?;
        let manifest: Manifest = read(self.manifest.as_bytes())
            .map_err(|error| Refusal::Bundle(format!("manifest: {error}")))?;
        if manifest.form != FORM || manifest.hierarchy != POST_QUANTUM {
            return refused(format!(
                "form {}, hierarchy {}",
                manifest.form,
                excerpt(&manifest.hierarchy)
            ));
        }
        if manifest.domain != installation {
            return refused(format!("of installation {}", excerpt(&manifest.domain)));
        }
        if manifest.bundle_sha256 != digest(self.bundle.as_bytes()) {
            return refused("certificates do not fit the manifest".to_owned());
        }
        manifest.collect(&self.bundle)
    }
}

impl Manifest {
    /// Reads the certificates and sorts them into anchors and intermediates as the manifest does.
    fn collect(self, text: &str) -> Result<Bundle, Refusal> {
        let sections: Vec<(SectionKind, Vec<u8>)> = PemObject::pem_slice_iter(text.as_bytes())
            .collect::<Result<_, _>>()
            .map_err(|_| Refusal::Bundle("certificates are not PEM".to_owned()))?;
        let count = self.anchors.len() + self.intermediates.len();
        let ends_with_the_last = text.trim_end().ends_with("-----END CERTIFICATE-----");
        if self.anchors.is_empty() || sections.len() != count || !ends_with_the_last {
            return Err(Refusal::Bundle(
                "no anchor, or other certificates than the manifest names".to_owned(),
            ));
        }
        let mut authorities = Vec::with_capacity(count);
        let named = self.anchors.iter().chain(&self.intermediates);
        for (index, (entry, (kind, der))) in named.zip(sections).enumerate() {
            if kind != SectionKind::Certificate || digest(&der) != entry.sha256 {
                return Err(Refusal::Bundle(format!(
                    "certificate {index} is not the one in the manifest"
                )));
            }
            let authority = Authority::read(der.into())
                .map_err(|error| Refusal::Bundle(format!("certificate {index}: {error}")))?;
            authorities.push(authority);
        }
        let intermediates = authorities.split_off(self.anchors.len());
        Ok(Bundle {
            version: self.version,
            anchors: authorities,
            intermediates,
            withdrawn: self
                .withdrawn
                .into_iter()
                .map(|entry| entry.sha256)
                .collect(),
        })
    }
}

impl Authority {
    fn read(der: CertificateDer<'static>) -> Result<Self, Refusal> {
        let certificate = Certificate::read(&der)?;
        let anchor = anchor_from_trusted_cert(&der)
            .map_err(|error| Refusal::Untrusted(error.to_string()))?
            .to_owned();
        Ok(Self {
            der,
            certificate,
            anchor,
        })
    }
}

impl Bundle {
    /// Reports whether a certificate was withdrawn before its end.
    pub(crate) fn is_withdrawn(&self, certificate: &Certificate) -> bool {
        self.withdrawn.contains(&certificate.digest)
    }

    /// Returns every authority of the bundle.
    pub(crate) fn authorities(&self) -> impl Iterator<Item = &Authority> {
        self.anchors.iter().chain(&self.intermediates)
    }
}

#[cfg(test)]
#[cfg(feature = "local-ca")]
mod tests;
