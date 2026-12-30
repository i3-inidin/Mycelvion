//! Certificates for programs that are not ours, such as the database of a test.

use rcgen::{KeyPair, PKCS_ML_DSA_65};

use super::{LocalAuthority, failed};
use crate::held::request_for;
use crate::{Name, Refusal};

/// What a program needs for its connections, each in PEM.
pub struct Files {
    /// Its certificate.
    pub certificate: String,
    /// The key of the certificate.
    pub key: String,
    /// The certificate of the authority, which it trusts.
    pub anchor: String,
}

impl LocalAuthority {
    /// Gives a program a certificate and its key.
    ///
    /// # Errors
    ///
    /// Returns an error when the name is not one of a component.
    pub fn files(&self, component: &str) -> Result<Files, Refusal> {
        let name = Name::new(&self.installation, component)?;
        let key = KeyPair::generate_for(&PKCS_ML_DSA_65).map_err(|error| failed(&error))?;
        let issued = self.issue(&name, &request_for(&name, &key)?)?;
        Ok(Files {
            certificate: issued.certificate,
            key: key.serialize_pem(),
            anchor: self.root.pem(),
        })
    }
}
