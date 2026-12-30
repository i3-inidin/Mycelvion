//! The identity of a running component: first certificate, renewal, and refreshed trust (K22 LLD
//! 4 and 5).

use std::fmt::Write as _;
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use mycelvion_wire::Timestamp;
use tokio::time::{Instant, interval_at, sleep_until};
use zeroize::Zeroizing;

use crate::anchors::Anchors;
use crate::authority::{AUTHORITY, AuthorityClient, Issued, Issuer};
use crate::connector::{self, Connector, Proof, Transport};
use crate::held::{self, Held};
use crate::tls::Shown;
use crate::trust::{BUNDLE_REFRESH, LIST_REFRESH, Source};
use crate::{Acceptor, BundleKey, Name, Pending, Refusal, Trust};

/// The pause between attempts to renew. A certificate has eight hours left when the first attempt
/// is made.
const RENEWAL_RETRY: Duration = Duration::from_secs(60);

/// What the installer gives a component for its first start (K22 LLD 4).
pub struct Enrolment {
    /// The name the component proves from now on.
    pub name: Name,
    /// The address of K22, an https URL.
    pub address: String,
    /// The credential. It is valid once, for this name.
    pub credential: Zeroizing<String>,
    /// The key that verifies the trust bundle. It comes with the package, never from K22.
    pub bundle_key: BundleKey,
    /// A file on the unit's own memory file system that keeps certificate and key over a restart of
    /// the process, because the credential is valid once. `None` means: do not keep them.
    pub state: Option<PathBuf>,
}

/// A component's certificate with its private key, and its trust in peers. Connections always show
/// the newest certificate.
pub struct Identity {
    name: Name,
    trust: Arc<Trust>,
    issuer: Arc<dyn Issuer>,
    held: Mutex<Held>,
    shown: Arc<Shown>,
    is_overdue: AtomicBool,
    state: Option<PathBuf>,
}

impl Identity {
    /// Gets the first certificate from K22, or goes on with the kept one after a restart. The trust
    /// bundle is loaded first, over a connection that is not authenticated yet; that is safe
    /// because the bundle carries its own signature. The credential is sent only after K22 has
    /// proved its name against that bundle.
    ///
    /// # Errors
    ///
    /// Returns why the component has no certificate it can use.
    pub async fn enrol(enrolment: Enrolment) -> Result<Self, Refusal> {
        let Enrolment {
            name,
            address,
            credential,
            bundle_key,
            state,
        } = enrolment;
        let client = |proof, shown| {
            let connector = Connector::new(AUTHORITY, proof, shown, true)?;
            AuthorityClient::new(&address, name.installation(), connector)
        };
        let first = client(Proof::Nothing, None)?.bundle().await?;
        let anchors = Arc::new(Anchors::new(name.installation(), bundle_key, &first)?);
        // Newer bundles and the lists come over connections that check K22's chain and name. They
        // cannot check its revocation: that needs the very list they load, which carries its own
        // signature.
        let source = client(Proof::Name(Arc::clone(&anchors)), None)?;
        let trust = Trust::over(anchors, Arc::new(source));
        let restored = match &state {
            Some(path) => Held::restore(path, &name, trust.anchors()),
            None => Err(Refusal::Own(
                "no certificate is kept over a restart".to_owned(),
            )),
        };
        let held = match restored {
            Ok(held) => held,
            Err(reason) => {
                let redeemer = Redeemer {
                    client: client(Proof::Full(Arc::clone(&trust)), None)?,
                    credential,
                };
                let (held, text) = Held::request(&name, &redeemer)
                    .await
                    .map_err(|error| with_remark(error, &reason))?;
                if let Some(path) = &state {
                    held::keep(path, &text)?;
                }
                held
            }
        };
        // From here on the component proves itself with its own certificate.
        let shown = Arc::new(Shown::default());
        shown.replace(Arc::clone(&held.certified));
        let proof = Proof::Full(Arc::clone(&trust));
        let issuer = client(proof, Some(Arc::clone(&shown)))?;
        Ok(Self {
            name,
            trust,
            issuer: Arc::new(issuer),
            held: Mutex::new(held),
            shown,
            is_overdue: AtomicBool::new(false),
            state,
        })
    }

    /// Creates an identity whose certificates come from a given issuer.
    ///
    /// # Errors
    ///
    /// Returns why the issuer gave no usable certificate.
    pub async fn create(
        name: Name,
        trust: Arc<Trust>,
        issuer: Arc<dyn Issuer>,
    ) -> Result<Self, Refusal> {
        let (held, _) = Held::request(&name, issuer.as_ref()).await?;
        let shown = Arc::new(Shown::default());
        shown.replace(Arc::clone(&held.certified));
        Ok(Self {
            name,
            trust,
            issuer,
            held: Mutex::new(held),
            shown,
            is_overdue: AtomicBool::new(false),
            state: None,
        })
    }

    /// Returns the component's own name.
    #[must_use]
    pub fn name(&self) -> &Name {
        &self.name
    }

    /// Returns the check of peers.
    #[must_use]
    pub fn trust(&self) -> &Arc<Trust> {
        &self.trust
    }

    /// Returns the serial number of the current certificate in hexadecimal.
    #[must_use]
    pub fn serial(&self) -> String {
        let mut text = String::new();
        for octet in &self.held().serial {
            // Writing to a text cannot fail.
            let _ = write!(text, "{octet:02x}");
        }
        text
    }

    fn held(&self) -> MutexGuard<'_, Held> {
        self.held.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// Gets a certificate for a new key.
    ///
    /// # Errors
    ///
    /// Returns why the issuer gave no usable certificate, or why it cannot be kept. The current one
    /// stays in use in the first case.
    pub async fn renew(&self) -> Result<(), Refusal> {
        let (held, text) = Held::request(&self.name, self.issuer.as_ref()).await?;
        self.shown.replace(Arc::clone(&held.certified));
        *self.held() = held;
        match &self.state {
            Some(path) => held::keep(path, &text),
            None => Ok(()),
        }
    }

    /// Keeps certificate, bundle and lists current for as long as the future is polled. It never
    /// stops the component: a failed refresh goes to `report`, shows in [`Identity::degraded`] and
    /// is tried again at the next interval.
    pub async fn run(&self, mut report: impl FnMut(Refusal) + Send) {
        let start = Instant::now();
        let mut bundles = interval_at(start + BUNDLE_REFRESH, BUNDLE_REFRESH);
        let mut lists = interval_at(start + LIST_REFRESH, LIST_REFRESH);
        let mut renewal = start + self.until_renewal();
        loop {
            let outcome = tokio::select! {
                _ = bundles.tick() => self.trust.refresh_bundle().await,
                _ = lists.tick() => self.trust.refresh_lists().await,
                () = sleep_until(renewal) => {
                    let outcome = self.renew().await;
                    self.is_overdue.store(outcome.is_err(), Ordering::Relaxed);
                    renewal = Instant::now() + self.until_renewal().max(RENEWAL_RETRY);
                    outcome
                }
            };
            if let Err(refusal) = outcome {
                report(refusal);
            }
        }
    }

    fn until_renewal(&self) -> Duration {
        self.held().until_renewal()
    }

    /// Returns the time until the current certificate ends.
    #[must_use]
    pub fn time_left(&self) -> Duration {
        self.held().end().since(Timestamp::now())
    }

    /// Returns why the identity is not in its normal state, or `None`.
    #[must_use]
    pub fn degraded(&self) -> Option<String> {
        let own = {
            let held = self.held();
            if held.has_expired() {
                Some("own certificate has expired".to_owned())
            } else if self.is_overdue.load(Ordering::Relaxed) {
                let end = held.end();
                Some(format!(
                    "own certificate could not be renewed and ends at {end}"
                ))
            } else {
                None
            }
        };
        let reasons: Vec<String> = own.into_iter().chain(self.trust.degraded()).collect();
        (!reasons.is_empty()).then(|| reasons.join("; "))
    }

    /// Returns the server side of connections. A client certificate is required when the server has
    /// only operations for components; otherwise one that is sent is checked just as strictly, and
    /// the operation decides whether it needs one.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Own`] when the TLS stack does not take the settings.
    pub fn acceptor(&self, is_certificate_required: bool) -> Result<Acceptor, Refusal> {
        Acceptor::new(
            Arc::clone(&self.shown),
            Arc::clone(&self.trust),
            is_certificate_required,
        )
    }

    /// Returns the client side of connections to one component that does not speak HTTP.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Own`] when the TLS stack does not take the settings.
    pub fn connector(&self, component: &str) -> Result<Connector, Refusal> {
        self.connect_to(component, false)
    }

    /// Returns an HTTP client for calls to one component.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Own`] when the TLS stack does not take the settings.
    pub fn transport(&self, component: &str) -> Result<Transport, Refusal> {
        self.connect_to(component, true).map(connector::transport)
    }

    fn connect_to(&self, component: &str, speaks_http: bool) -> Result<Connector, Refusal> {
        let proof = Proof::Full(Arc::clone(&self.trust));
        Connector::new(component, proof, Some(Arc::clone(&self.shown)), speaks_http)
    }
}

#[cfg(feature = "local-ca")]
impl Identity {
    /// Returns the serial number of the current certificate without leading zeros.
    pub(crate) fn raw_serial(&self) -> Vec<u8> {
        self.held().serial.clone()
    }

    /// Returns what the component presents to its peers.
    #[cfg(test)]
    pub(crate) fn presented(&self) -> Vec<rustls::pki_types::CertificateDer<'static>> {
        self.held().certified.cert.clone()
    }
}

/// Adds to a failed call why the kept certificate was of no use. The kind of the refusal stays,
/// because it says whether waiting helps.
fn with_remark(error: Refusal, remark: &Refusal) -> Refusal {
    match error {
        Refusal::Authority(reason) => Refusal::Authority(format!("{reason}; {remark}")),
        Refusal::Unreachable(reason) => Refusal::Unreachable(format!("{reason}; {remark}")),
        other => other,
    }
}

/// Gets the first certificate with the single-use credential.
struct Redeemer {
    client: AuthorityClient,
    credential: Zeroizing<String>,
}

impl Issuer for Redeemer {
    fn issue<'a>(&'a self, request: &'a str) -> Pending<'a, Issued> {
        Box::pin(self.client.enrol(&self.credential, request))
    }
}

#[cfg(test)]
#[cfg(feature = "local-ca")]
mod tests;
