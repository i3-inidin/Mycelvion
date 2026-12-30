//! What trust needs to know about a certificate, read once from its DER form.

use mycelvion_wire::Hash;
use rustls::pki_types::CertificateDer;
use time::OffsetDateTime;
use x509_parser::certificate::X509Certificate;
use x509_parser::extensions::{DistributionPointName, GeneralName, ParsedExtension};
use x509_parser::prelude::FromDer;
use x509_parser::x509::SubjectPublicKeyInfo;

use crate::refusal::excerpt;
use crate::{Name, Refusal};

/// The object identifier of ML-DSA-65 in keys and signatures (RFC 9881).
pub(crate) const ML_DSA_65: &str = "2.16.840.1.101.3.4.3.18";

/// Names one revocation list: the authority that signs it and one of its partitions.
#[derive(Debug, Clone, PartialEq, Eq, Hash)]
pub(crate) struct ListAddress {
    pub(crate) authority: String,
    pub(crate) partition: u16,
}

impl ListAddress {
    /// Reads the end of the address that K22 puts into certificates for their revocation list:
    /// `/authorities/<authority>/lists/<partition>`.
    fn parse(address: &str) -> Option<Self> {
        let (rest, partition) = address.rsplit_once("/lists/")?;
        let (_, authority) = rest.rsplit_once("/authorities/")?;
        let is_authority = (1..=128).contains(&authority.len())
            && authority
                .bytes()
                .all(|octet| octet.is_ascii_alphanumeric() || b"._-".contains(&octet));
        let is_partition = (1..=3).contains(&partition.len())
            && partition.bytes().all(|octet| octet.is_ascii_digit());
        if !is_authority || !is_partition {
            return None;
        }
        Some(Self {
            authority: authority.to_owned(),
            partition: partition.parse().ok()?,
        })
    }
}

/// A certificate with an ML-DSA-65 key. Its signature is not checked here.
pub(crate) struct Certificate {
    /// The SHA-256 of the DER form in hexadecimal.
    pub(crate) digest: String,
    /// The DER form of the subject public key info.
    pub(crate) key_info: Vec<u8>,
    /// The public key alone.
    pub(crate) key: Vec<u8>,
    /// The serial number without leading zeros.
    pub(crate) serial: Vec<u8>,
    pub(crate) not_before: OffsetDateTime,
    pub(crate) not_after: OffsetDateTime,
    /// The component name, or why there is none; an authority has none.
    pub(crate) name: Result<Name, Refusal>,
    /// Where the revocation list of this certificate is, if the certificate says so.
    pub(crate) list: Option<ListAddress>,
    /// Whether the key may sign revocation lists.
    pub(crate) signs_lists: bool,
}

impl Certificate {
    /// Reads a certificate. One with another key than ML-DSA-65 is refused.
    pub(crate) fn read(der: &CertificateDer<'_>) -> Result<Self, Refusal> {
        let (rest, parsed) = X509Certificate::from_der(der)
            .map_err(|_| Refusal::Untrusted("certificate cannot be read".to_owned()))?;
        if !rest.is_empty() {
            return Err(Refusal::Untrusted("bytes after a certificate".to_owned()));
        }
        Ok(Self {
            digest: digest(der),
            key_info: parsed.public_key().raw.to_vec(),
            key: key_of(parsed.public_key())?,
            serial: without_zeros(parsed.raw_serial()),
            not_before: parsed.validity().not_before.to_datetime(),
            not_after: parsed.validity().not_after.to_datetime(),
            name: name_of(&parsed),
            list: list_of(&parsed),
            signs_lists: signs_lists(&parsed),
        })
    }

    /// Reports whether a time lies within the life of the certificate.
    pub(crate) fn is_valid_at(&self, time: OffsetDateTime) -> bool {
        self.not_before <= time && time <= self.not_after
    }
}

/// Returns the SHA-256 of a DER form in hexadecimal, as the manifest of a bundle writes it.
pub(crate) fn digest(der: &[u8]) -> String {
    Hash::sha256(der)
        .as_str()
        .trim_start_matches("sha256:")
        .to_owned()
}

/// Returns a serial number without leading zeros, so that every encoding of it is equal.
pub(crate) fn without_zeros(serial: &[u8]) -> Vec<u8> {
    serial
        .iter()
        .copied()
        .skip_while(|octet| *octet == 0)
        .collect()
}

/// Returns the key of a subject public key info. Only ML-DSA-65 is accepted.
pub(crate) fn key_of(info: &SubjectPublicKeyInfo<'_>) -> Result<Vec<u8>, Refusal> {
    let algorithm = info.algorithm.algorithm.to_id_string();
    if algorithm != ML_DSA_65 || info.algorithm.parameters.is_some() {
        return Err(Refusal::Untrusted(format!(
            "key of algorithm {} instead of ML-DSA-65",
            excerpt(&algorithm)
        )));
    }
    Ok(info.subject_public_key.data.to_vec())
}

/// Returns the name in a certificate. The profile `mycelvion-component` allows exactly one URI
/// name, DNS service names and an empty subject, so a certificate with more is not one of a
/// component.
fn name_of(certificate: &X509Certificate<'_>) -> Result<Name, Refusal> {
    let other = || Refusal::Name("certificate with other names".to_owned());
    let names = certificate
        .subject_alternative_name()
        .ok()
        .flatten()
        .ok_or_else(other)?;
    if certificate.subject().iter_rdn().next().is_some() {
        return Err(other());
    }
    single_uri(&names.value.general_names)
        .ok_or_else(other)
        .and_then(Name::parse)
}

/// Returns the only URI among names, or `None` when there is another number of them or a name
/// that is neither a URI nor a DNS name.
pub(crate) fn single_uri<'a>(names: &[GeneralName<'a>]) -> Option<&'a str> {
    let mut found = None;
    for name in names {
        match name {
            GeneralName::URI(uri) if found.is_none() => found = Some(*uri),
            GeneralName::DNSName(_) => {}
            _ => return None,
        }
    }
    found
}

fn list_of(certificate: &X509Certificate<'_>) -> Option<ListAddress> {
    certificate
        .extensions()
        .iter()
        .filter_map(|extension| match extension.parsed_extension() {
            ParsedExtension::CRLDistributionPoints(points) => Some(points.iter()),
            _ => None,
        })
        .flatten()
        .filter_map(|point| match &point.distribution_point {
            Some(DistributionPointName::FullName(names)) => Some(names.iter()),
            _ => None,
        })
        .flatten()
        .find_map(|name| match name {
            GeneralName::URI(address) => ListAddress::parse(address),
            _ => None,
        })
}

/// Reports whether a certificate belongs to an authority whose key may sign revocation lists.
fn signs_lists(certificate: &X509Certificate<'_>) -> bool {
    let may_sign = match certificate.key_usage() {
        Ok(Some(usage)) => usage.value.crl_sign(),
        Ok(None) => true,
        Err(_) => false,
    };
    certificate.is_ca() && may_sign
}
