//! Plays K18 as far as components check signatures: it publishes the keys of a test.

use std::future::ready;
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use http::StatusCode;
use mycelvion_contract::{Catalogue, Cause};
use mycelvion_service::local_installation::{Installation, catalogue};
use mycelvion_service::{Answer, Outcome, Provided, Request, Server};

use super::{LocalKeys, parts};
use crate::keys::CONTRACT;

/// A key service without a key store.
pub struct KeyService {
    /// The keys it publishes. Whoever has the service can sign with them.
    pub keys: Arc<LocalKeys>,
    address: String,
    kept: Arc<Kept>,
}

struct Kept {
    keys: Arc<LocalKeys>,
    catalogue: Arc<Catalogue>,
    failure: Mutex<Option<&'static str>>,
}

impl KeyService {
    /// Starts without any keys.
    ///
    /// # Errors
    ///
    /// Returns why it cannot start.
    pub async fn start(installation: &Installation) -> Result<Self, Cause> {
        let keys = Arc::<LocalKeys>::default();
        let kept = Arc::new(Kept {
            keys: Arc::clone(&keys),
            catalogue: catalogue("k18")?,
            failure: Mutex::default(),
        });
        let publish = |kept: Arc<Kept>, request: Request| ready(kept.publish(&request));
        let provided = Provided::new(CONTRACT)?.handle("jwksForPurpose", &kept, publish);
        let server = Server::new(parts("k18", provided)?)?;
        let address = installation.serve("k18", server).await?;
        Ok(Self {
            keys,
            address,
            kept,
        })
    }

    /// Returns where the key service listens.
    #[must_use]
    pub fn address(&self) -> &str {
        &self.address
    }

    /// Lets every question fail with a reason such as `halted.provider`, until `None` ends that.
    pub fn fail(&self, reason: Option<&'static str>) {
        *self.kept.failure() = reason;
    }
}

impl Kept {
    fn failure(&self) -> MutexGuard<'_, Option<&'static str>> {
        self.failure.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn publish(&self, request: &Request) -> Outcome {
        if let Some(reason) = *self.failure() {
            return Err(self.catalogue.problem(reason));
        }
        let keys = self
            .keys
            .published(request.path("purpose").unwrap_or_default());
        let keys = keys.map_err(|error| self.catalogue.unexpected(error))?;
        let keys = keys.ok_or_else(|| self.catalogue.problem("invalid.not_found"))?;
        Ok(Answer::of(
            StatusCode::OK,
            "application/jwk-set+json",
            &keys,
        ))
    }
}
