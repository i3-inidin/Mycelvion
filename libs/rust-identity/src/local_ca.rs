//! A certificate authority inside one process, so that tests can give components certificates. It
//! keeps its key in memory and exists only behind the feature `local-ca`; a running installation
//! gets its certificates from K22.

mod files;

use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use aws_lc_rs::signature::{ML_DSA_65, UnparsedPublicKey};
use base64::prelude::{BASE64_STANDARD, Engine as _};
use mycelvion_wire::Timestamp;
use rcgen::string::Ia5String;
use rcgen::{
    BasicConstraints, CertificateParams, CertificateRevocationListParams, CertifiedIssuer,
    CrlDistributionPoint, DistinguishedName, DnType, ExtendedKeyUsagePurpose, IsCa, KeyIdMethod,
    KeyPair, KeyUsagePurpose, PKCS_ML_DSA_65, PublicKeyData, RevokedCertParams, SanType,
    SerialNumber, SignatureAlgorithm, SigningKey as _,
};
use rustls::pki_types::CertificateSigningRequestDer;
use rustls::pki_types::pem::PemObject;
use time::OffsetDateTime;
use x509_parser::certification_request::X509CertificationRequest;
use x509_parser::extensions::ParsedExtension;
use x509_parser::prelude::FromDer;

use crate::authority::{Issued, Issuer};
use crate::bundle::{Entry, FORM, Manifest, POST_QUANTUM};
use crate::certificate::{digest, key_of, single_uri};
use crate::envelope::{message, seal};
use crate::{BundleKey, Identity, Name, Pending, Refusal, SignedBundle, Source, Trust};

pub use files::Files;

/// The name of the authority in addresses.
const ID: &str = "development";

/// Lifetimes of K22 LLD 3 and 4; the root needs no more than a year.
const LIFETIME: Duration = Duration::from_hours(24);
const BACKDATE: Duration = Duration::from_mins(5);
const ROOT_LIFETIME: Duration = Duration::from_hours(365 * 24);

/// Issues, lists and revokes certificates of one installation.
pub struct LocalAuthority {
    installation: String,
    address: String,
    root: CertifiedIssuer<'static, KeyPair>,
    changes: Mutex<Changes>,
}

/// What happened to the certificates of the authority.
struct Changes {
    version: u64,
    number: u64,
    revoked: Vec<(Vec<u8>, OffsetDateTime)>,
    withdrawn: Vec<Entry>,
}

impl LocalAuthority {
    /// Creates an authority with a new key. The address is the one components reach it at; it goes
    /// into certificates as the address of the revocation list.
    ///
    /// # Errors
    ///
    /// Returns an error when the key or its certificate cannot be made.
    pub fn new(installation: &str, address: &str) -> Result<Arc<Self>, Refusal> {
        let now = OffsetDateTime::now_utc();
        let mut params = CertificateParams::default();
        params.not_before = now - BACKDATE;
        params.not_after = now + ROOT_LIFETIME;
        params.distinguished_name.push(
            DnType::CommonName,
            format!("Mycelvion development root {installation}"),
        );
        params.is_ca = IsCa::Ca(BasicConstraints::Constrained(0));
        params.key_usages = vec![KeyUsagePurpose::KeyCertSign, KeyUsagePurpose::CrlSign];
        let key = KeyPair::generate_for(&PKCS_ML_DSA_65).map_err(|error| failed(&error))?;
        Ok(Arc::new(Self {
            installation: installation.to_owned(),
            address: address.to_owned(),
            root: CertifiedIssuer::self_signed(params, key).map_err(|error| failed(&error))?,
            changes: Mutex::new(Changes {
                version: 1,
                number: 0,
                revoked: Vec::new(),
                withdrawn: Vec::new(),
            }),
        }))
    }

    fn changes(&self) -> MutexGuard<'_, Changes> {
        self.changes.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Returns the key that verifies the trust bundle.
    ///
    /// # Errors
    ///
    /// Returns an error when the key cannot be read back.
    pub fn bundle_key(&self) -> Result<BundleKey, Refusal> {
        BundleKey::read(self.root.key().subject_public_key_info())
    }

    /// Creates a certificate for a name from a request in PEM. The request must carry an ML-DSA-65
    /// key, be signed with it, and ask for exactly this name.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Authority`] for every other request.
    pub fn issue(&self, name: &Name, request: &str) -> Result<Issued, Refusal> {
        let key = Requested(requested_key(name, request)?);
        let now = OffsetDateTime::now_utc();
        let uri = Ia5String::try_from(name.to_string()).map_err(|error| failed(&error))?;
        let list = format!(
            "{}/v1/tenants/{}/authorities/{ID}/lists/0",
            self.address, self.installation
        );
        let mut params = CertificateParams::default();
        params.not_before = now - BACKDATE;
        params.not_after = now + LIFETIME;
        params.distinguished_name = DistinguishedName::new();
        params.subject_alt_names = vec![SanType::URI(uri)];
        params.key_usages = vec![KeyUsagePurpose::DigitalSignature];
        params.extended_key_usages = vec![
            ExtendedKeyUsagePurpose::ClientAuth,
            ExtendedKeyUsagePurpose::ServerAuth,
        ];
        params.crl_distribution_points = vec![CrlDistributionPoint { uris: vec![list] }];
        let certificate = params
            .signed_by(&key, &self.root)
            .map_err(|error| failed(&error))?;
        Ok(Issued {
            certificate: certificate.pem(),
            chain: vec![self.root.pem()],
        })
    }

    /// Puts the current certificate of a component on the revocation list.
    pub fn revoke(&self, component: &Identity) {
        let entry = (component.raw_serial(), OffsetDateTime::now_utc());
        self.changes().revoked.push(entry);
    }

    /// Marks the root as withdrawn in the next bundle, as Catenarch does for an authority that must
    /// no longer be trusted.
    pub fn withdraw_root(&self) {
        let mut changes = self.changes();
        changes.version += 1;
        changes.withdrawn.push(self.entry());
    }

    fn entry(&self) -> Entry {
        Entry {
            sha256: digest(self.root.der()),
            subject: "Mycelvion development root".to_owned(),
        }
    }

    /// Gives a component of this process its identity without a call to K22.
    ///
    /// # Errors
    ///
    /// Returns an error when the name is not one of a component.
    pub async fn identity(self: &Arc<Self>, component: &str) -> Result<Identity, Refusal> {
        let name = Name::new(&self.installation, component)?;
        let source: Arc<dyn Source> = Arc::<Self>::clone(self);
        let trust = Trust::load(&self.installation, self.bundle_key()?, source).await?;
        let issuer = IssuerFor {
            authority: Arc::clone(self),
            name: name.clone(),
        };
        Identity::create(name, trust, Arc::new(issuer)).await
    }

    fn signed_bundle(&self) -> Result<SignedBundle, Refusal> {
        let (version, withdrawn) = {
            let changes = self.changes();
            (changes.version, changes.withdrawn.clone())
        };
        let bundle = self.root.pem();
        let manifest = Manifest {
            form: FORM,
            domain: self.installation.clone(),
            hierarchy: POST_QUANTUM.to_owned(),
            version,
            issued: Timestamp::now().to_string(),
            anchors: vec![self.entry()],
            intermediates: Vec::new(),
            withdrawn,
            bundle_sha256: digest(bundle.as_bytes()),
        };
        let manifest = serde_json::to_string(&manifest)
            .map_err(|_| Refusal::Authority("manifest cannot be written".to_owned()))?;
        let payload = manifest.as_bytes();
        let signature = self
            .root
            .key()
            .sign(&message(payload))
            .map_err(|error| failed(&error))?;
        let envelope = seal(payload, &self.bundle_key()?.id(), &signature);
        Ok(SignedBundle {
            bundle,
            manifest,
            signature: BASE64_STANDARD.encode(envelope),
        })
    }

    /// Signs a new list on every call.
    fn signed_list(&self) -> Result<Vec<u8>, Refusal> {
        let now = OffsetDateTime::now_utc();
        let mut changes = self.changes();
        changes.number += 1;
        let revoked = changes
            .revoked
            .iter()
            .map(|(serial, time)| RevokedCertParams {
                serial_number: SerialNumber::from_slice(serial),
                revocation_time: *time,
                reason_code: None,
                invalidity_date: None,
            });
        let list = CertificateRevocationListParams {
            this_update: now - BACKDATE,
            next_update: now + LIFETIME,
            crl_number: SerialNumber::from(changes.number),
            issuing_distribution_point: None,
            revoked_certs: revoked.collect(),
            key_identifier_method: KeyIdMethod::Sha256,
        };
        let signed = list.signed_by(&self.root).map_err(|error| failed(&error))?;
        Ok(signed.der().to_vec())
    }
}

impl Source for LocalAuthority {
    fn bundle(&self) -> Pending<'_, SignedBundle> {
        Box::pin(async move { self.signed_bundle() })
    }

    fn revocation_list<'a>(&'a self, authority: &'a str, partition: u16) -> Pending<'a, Vec<u8>> {
        Box::pin(async move {
            if authority != ID || partition != 0 {
                return Err(Refusal::Authority("no such list".to_owned()));
            }
            self.signed_list()
        })
    }
}

/// Issues certificates for one name.
struct IssuerFor {
    authority: Arc<LocalAuthority>,
    name: Name,
}

impl Issuer for IssuerFor {
    fn issue<'a>(&'a self, request: &'a str) -> Pending<'a, Issued> {
        Box::pin(async move { self.authority.issue(&self.name, request) })
    }
}

/// The public key of a request.
struct Requested(Vec<u8>);

impl PublicKeyData for Requested {
    fn der_bytes(&self) -> &[u8] {
        &self.0
    }

    fn algorithm(&self) -> &'static SignatureAlgorithm {
        &PKCS_ML_DSA_65
    }
}

/// Reads a request and returns its key when the request meets the profile.
fn requested_key(name: &Name, request: &str) -> Result<Vec<u8>, Refusal> {
    let refused = |reason: &str| Refusal::Authority(format!("certificate request {reason}"));
    let der = CertificateSigningRequestDer::from_pem_slice(request.as_bytes())
        .map_err(|_| refused("is not PEM"))?;
    let (_, parsed) =
        X509CertificationRequest::from_der(&der).map_err(|_| refused("cannot be read"))?;
    let content = &parsed.certification_request_info;
    let key = key_of(&content.subject_pki)?;
    UnparsedPublicKey::new(&ML_DSA_65, &key)
        .verify(content.raw, &parsed.signature_value.data)
        .map_err(|_| refused("is not signed with its key"))?;
    let mut extensions = parsed.requested_extensions().into_iter().flatten();
    let asked = extensions.find_map(|extension| match extension {
        ParsedExtension::SubjectAlternativeName(names) => single_uri(&names.general_names),
        _ => None,
    });
    if asked != Some(name.to_string().as_str()) {
        return Err(refused("is for another name"));
    }
    Ok(key)
}

fn failed(error: &rcgen::Error) -> Refusal {
    Refusal::Authority(error.to_string())
}
