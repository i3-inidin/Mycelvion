//! The signature of a trust bundle and the key that verifies it (format
//! `catenarch/trust-bundle/v1`, K22 LLD 5).

use aws_lc_rs::digest;
use aws_lc_rs::signature::{ML_DSA_65, UnparsedPublicKey};
use rustls::pki_types::SubjectPublicKeyInfoDer;
use rustls::pki_types::pem::PemObject;
use x509_parser::prelude::FromDer;
use x509_parser::x509::SubjectPublicKeyInfo;

use crate::Refusal;
use crate::certificate::key_of;

/// What the signature covers besides the manifest, so that it fits nothing else.
const DOMAIN: &[u8] = b"catenarch/trust-bundle/v1";

/// The name of the only accepted algorithm inside an envelope.
const ALGORITHM: &[u8] = b"ML-DSA-65";

/// The length of an ML-DSA-65 signature.
const SIGNATURE: usize = 3309;

/// The tags of the envelope in DER.
const OCTET_STRING: u8 = 0x04;
const UTF8_STRING: u8 = 0x0c;
const SEQUENCE: u8 = 0x30;

/// The key that verifies the trust bundle. It comes with the package, never from K22.
#[derive(Clone)]
pub struct BundleKey {
    info: Vec<u8>,
    key: Vec<u8>,
}

impl BundleKey {
    /// Reads the PEM form of the key.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Bundle`] when the text holds no ML-DSA-65 public key.
    pub fn from_pem(text: &str) -> Result<Self, Refusal> {
        let info = SubjectPublicKeyInfoDer::from_pem_slice(text.as_bytes())
            .map_err(|_| Refusal::Bundle("bundle key is not PEM".to_owned()))?;
        Self::read(info.to_vec())
    }

    /// Takes the DER form of the subject public key info.
    pub(crate) fn read(info: Vec<u8>) -> Result<Self, Refusal> {
        let key = match SubjectPublicKeyInfo::from_der(&info) {
            Ok(([], parsed)) => key_of(&parsed),
            _ => Err(Refusal::Bundle("bundle key cannot be read".to_owned())),
        }?;
        Ok(Self { info, key })
    }

    /// Checks that an envelope carries exactly this payload under this key. Everything in the
    /// envelope but the signature is known, so it is compared as a whole; a second encoding of the
    /// same content is refused too.
    pub(crate) fn verify(&self, envelope: &[u8], payload: &[u8]) -> Result<(), Refusal> {
        let start = envelope.len().saturating_sub(SIGNATURE);
        let signature = &envelope[start..];
        if seal(payload, &self.id(), signature) != envelope {
            return Err(Refusal::Bundle(
                "envelope is not one over this manifest with the installed key".to_owned(),
            ));
        }
        UnparsedPublicKey::new(&ML_DSA_65, &self.key)
            .verify(&message(payload), signature)
            .map_err(|_| Refusal::Bundle("signature of the manifest is not valid".to_owned()))
    }

    /// Returns the identifier of the key in envelopes: the SHA-256 of its public key info.
    pub(crate) fn id(&self) -> Vec<u8> {
        digest::digest(&digest::SHA256, &self.info)
            .as_ref()
            .to_vec()
    }
}

/// Returns the bytes that the signature of an envelope covers.
pub(crate) fn message(payload: &[u8]) -> Vec<u8> {
    [DOMAIN, &[0], payload].concat()
}

/// Returns the DER form of an envelope: payload, algorithm, key identifier and signature.
pub(crate) fn seal(payload: &[u8], key_id: &[u8], signature: &[u8]) -> Vec<u8> {
    let content = [
        element(OCTET_STRING, payload),
        element(UTF8_STRING, ALGORITHM),
        element(OCTET_STRING, key_id),
        element(OCTET_STRING, signature),
    ];
    element(SEQUENCE, &content.concat())
}

/// Returns one DER element: tag, shortest form of the length, content.
fn element(tag: u8, content: &[u8]) -> Vec<u8> {
    let length: Vec<u8> = content
        .len()
        .to_be_bytes()
        .into_iter()
        .skip_while(|octet| *octet == 0)
        .collect();
    let mut encoded = vec![tag];
    match length.as_slice() {
        [] => encoded.push(0),
        [short] if *short < 0x80 => encoded.push(*short),
        long => {
            encoded.push(long.iter().fold(0x80, |count, _| count + 1));
            encoded.extend(long);
        }
    }
    encoded.extend(content);
    encoded
}

#[cfg(test)]
mod tests {
    use super::element;

    #[test]
    fn lengths_have_their_shortest_form() {
        for (length, head) in [
            (0, vec![4, 0]),
            (1, vec![4, 1]),
            (127, vec![4, 127]),
            (128, vec![4, 0x81, 128]),
            (256, vec![4, 0x82, 1, 0]),
            (70_000, vec![4, 0x83, 1, 0x11, 0x70]),
        ] {
            let encoded = element(4, &vec![7; length]);
            assert_eq!(encoded[..head.len()], head[..], "{length} octets");
            assert_eq!(encoded.len(), head.len() + length);
        }
    }
}
