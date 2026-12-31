//! Who connects in a test: components with a certificate of the authority, and strangers.

use std::sync::Arc;

use super::LocalAuthority;
use crate::connector::{Connector, Proof, transport};
use crate::{Identity, Issued, Issuer, Name, Pending, Refusal, Source, Transport, Trust};

impl LocalAuthority {
    /// Gives a component of this process its identity without a call to K22.
    ///
    /// # Errors
    ///
    /// Returns an error when the name is not one of a component.
    pub async fn identity(self: &Arc<Self>, component: &str) -> Result<Identity, Refusal> {
        let name = Name::new(&self.installation, component)?;
        let issuer = IssuerFor {
            authority: Arc::clone(self),
            name: name.clone(),
        };
        Identity::create(name, self.trust().await?, Arc::new(issuer)).await
    }

    /// Returns the client with which somebody without a certificate calls a component.
    ///
    /// # Errors
    ///
    /// Returns an error when the TLS stack does not take the settings.
    pub async fn stranger(self: &Arc<Self>, component: &str) -> Result<Transport, Refusal> {
        let proof = Proof::Full(self.trust().await?);
        Ok(transport(Connector::new(component, proof, None, true)?))
    }

    /// Returns the trust in the certificates of the authority.
    async fn trust(self: &Arc<Self>) -> Result<Arc<Trust>, Refusal> {
        let source: Arc<dyn Source> = Arc::<Self>::clone(self);
        Trust::load(&self.installation, self.bundle_key()?, source).await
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
