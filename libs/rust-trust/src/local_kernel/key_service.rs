//! Plays K18 as far as components check signatures and need data keys: it publishes the keys of a
//! test, and wraps and opens data keys.

use std::future::ready;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use http::StatusCode;
use mycelvion_contract::{Catalogue, Cause, Problem};
use mycelvion_service::local_installation::{Installation, catalogue};
use mycelvion_service::{Answer, Outcome, Provided, Request, Server};

use super::wrapping::WrappingKeys;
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
    wrapping: WrappingKeys,
    catalogue: Arc<Catalogue>,
    failure: Mutex<Option<&'static str>>,
    /// How often somebody has asked for verification keys.
    questions: AtomicUsize,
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
            wrapping: WrappingKeys::default(),
            catalogue: catalogue("k18")?,
            failure: Mutex::default(),
            questions: AtomicUsize::default(),
        });
        let publish = |kept: Arc<Kept>, request: Request| ready(kept.publish(&request));
        let wrap = |kept: Arc<Kept>, request: Request| ready(kept.wrap(&request));
        let unwrap = |kept: Arc<Kept>, request: Request| ready(kept.unwrap(&request));
        let provided = Provided::new(CONTRACT)?
            .handle("jwksForPurpose", &kept, publish)
            .handle("wrap", &kept, wrap)
            .handle("unwrap", &kept, unwrap);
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

    /// Returns how often somebody has asked for verification keys.
    #[must_use]
    pub fn questions(&self) -> usize {
        self.kept.questions.load(Ordering::Relaxed)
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

    /// Refuses as long as the test wants it.
    fn working(&self) -> Result<(), Problem> {
        let failure = *self.failure();
        failure.map_or(Ok(()), |reason| Err(self.catalogue.problem(reason)))
    }

    fn wrap(&self, request: &Request) -> Outcome {
        self.working()?;
        self.wrapping.wrap(&self.catalogue, request)
    }

    fn unwrap(&self, request: &Request) -> Outcome {
        self.working()?;
        self.wrapping.open(&self.catalogue, request)
    }

    fn publish(&self, request: &Request) -> Outcome {
        self.questions.fetch_add(1, Ordering::Relaxed);
        self.working()?;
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
