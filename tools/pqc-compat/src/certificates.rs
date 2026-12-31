//! Certificates for one test: an authority and what it issues, in memory and as files.

use std::fs;
use std::path::Path;

use rcgen::{
    BasicConstraints, CertificateParams, CertifiedIssuer, DnType, ExtendedKeyUsagePurpose, IsCa,
    KeyPair, KeyUsagePurpose, SignatureAlgorithm,
};
use rustls::pki_types::{CertificateDer, PrivateKeyDer, PrivatePkcs8KeyDer};

use crate::settings::Failure;

/// The name in the certificate of every server in these tests.
pub const SERVER: &str = "peer.test";

/// The name in the certificate of every client in these tests.
pub const CLIENT: &str = "client.test";

/// A certificate authority that lives as long as one test.
pub struct Authority {
    issuer: CertifiedIssuer<'static, KeyPair>,
    algorithm: &'static SignatureAlgorithm,
}

impl Authority {
    /// Creates an authority with a new key of an algorithm. Everything it issues has a key of the
    /// same algorithm.
    ///
    /// # Errors
    ///
    /// Returns an error when the key or the certificate cannot be made.
    pub fn new(algorithm: &'static SignatureAlgorithm) -> Result<Self, Failure> {
        let mut params = CertificateParams::default();
        params
            .distinguished_name
            .push(DnType::CommonName, "compatibility test authority");
        params.is_ca = IsCa::Ca(BasicConstraints::Constrained(0));
        params.key_usages = vec![KeyUsagePurpose::KeyCertSign, KeyUsagePurpose::CrlSign];
        let issuer = CertifiedIssuer::self_signed(params, KeyPair::generate_for(algorithm)?)?;
        Ok(Self { issuer, algorithm })
    }

    /// Issues a certificate for a name, usable by servers and clients.
    ///
    /// # Errors
    ///
    /// Returns an error when the key or the certificate cannot be made.
    pub fn issue(&self, name: &str) -> Result<Holder, Failure> {
        let mut params = CertificateParams::new([name.to_owned()])?;
        params.key_usages = vec![KeyUsagePurpose::DigitalSignature];
        params.extended_key_usages = vec![
            ExtendedKeyUsagePurpose::ServerAuth,
            ExtendedKeyUsagePurpose::ClientAuth,
        ];
        let key = KeyPair::generate_for(self.algorithm)?;
        let certificate = params.signed_by(&key, &self.issuer)?;
        Ok(Holder {
            certificate: certificate.der().clone(),
            text: certificate.pem(),
            key,
        })
    }

    /// Returns the authority's own certificate.
    #[must_use]
    pub fn certificate(&self) -> CertificateDer<'static> {
        self.issuer.der().clone()
    }

    /// Writes what a program of another stack needs for one role into a directory.
    ///
    /// # Errors
    ///
    /// Returns an error when a file cannot be written.
    pub fn write(&self, directory: &Path, role: &str, holder: &Holder) -> Result<(), Failure> {
        fs::write(directory.join("authority.pem"), self.issuer.pem())?;
        fs::write(directory.join(format!("{role}.pem")), &holder.text)?;
        fs::write(
            directory.join(format!("{role}.key")),
            holder.key.serialize_pem(),
        )?;
        Ok(())
    }
}

/// A certificate with its private key.
pub struct Holder {
    certificate: CertificateDer<'static>,
    text: String,
    key: KeyPair,
}

impl Holder {
    /// Returns the certificate chain without the authority.
    #[must_use]
    pub fn chain(&self) -> Vec<CertificateDer<'static>> {
        vec![self.certificate.clone()]
    }

    /// Returns the private key.
    #[must_use]
    pub fn key(&self) -> PrivateKeyDer<'static> {
        PrivatePkcs8KeyDer::from(self.key.serialize_der()).into()
    }
}
