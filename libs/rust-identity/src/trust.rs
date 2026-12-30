//! Trust in peers: chain, name and revocation of a presented certificate (K22 LLD 5).

use std::sync::Arc;
use std::time::Duration;

use mycelvion_wire::Timestamp;
use rustls::pki_types::CertificateDer;
use tokio::time::timeout;

use crate::anchors::{Anchors, Moment, Usage};
use crate::certificate::{Certificate, ListAddress};
use crate::lists::Lists;
use crate::{BundleKey, Name, Pending, Refusal, SignedBundle};

/// The intervals of K22 LLD 5.
pub(crate) const BUNDLE_REFRESH: Duration = Duration::from_mins(10);
pub(crate) const LIST_REFRESH: Duration = Duration::from_mins(5);

/// How long a peer waits for a list that is not in memory yet.
const FETCH: Duration = Duration::from_secs(5);

/// Delivers trust material: the K22 client, or the authority itself inside a test.
pub trait Source: Send + Sync {
    /// Returns the newest signed trust bundle.
    fn bundle(&self) -> Pending<'_, SignedBundle>;

    /// Returns the newest list of one partition of an authority in DER.
    fn revocation_list<'a>(&'a self, authority: &'a str, partition: u16) -> Pending<'a, Vec<u8>>;
}

/// Checks peers of one installation.
pub struct Trust {
    anchors: Arc<Anchors>,
    lists: Lists,
    source: Arc<dyn Source>,
}

impl Trust {
    /// Creates the trust of one installation from the bundle key installed out of band, and loads
    /// the first bundle.
    ///
    /// # Errors
    ///
    /// Returns an error when the source has no bundle that this key signed for the installation.
    pub async fn load(
        installation: &str,
        key: BundleKey,
        source: Arc<dyn Source>,
    ) -> Result<Arc<Self>, Refusal> {
        let first = source.bundle().await?;
        let anchors = Anchors::new(installation, key, &first)?;
        Ok(Self::over(Arc::new(anchors), source))
    }

    /// Creates the trust in known authorities.
    pub(crate) fn over(anchors: Arc<Anchors>, source: Arc<dyn Source>) -> Arc<Self> {
        Arc::new(Self {
            anchors,
            lists: Lists::default(),
            source,
        })
    }

    pub(crate) fn anchors(&self) -> &Arc<Anchors> {
        &self.anchors
    }

    /// Verifies the chain a peer presented for one use and that its certificate is not revoked,
    /// and returns its name.
    ///
    /// # Errors
    ///
    /// Returns why the peer must not be accepted.
    pub async fn check(
        &self,
        presented: &[CertificateDer<'_>],
        usage: Usage,
    ) -> Result<Name, Refusal> {
        self.check_at(presented, usage, Moment::now()).await
    }

    async fn check_at(
        &self,
        presented: &[CertificateDer<'_>],
        usage: Usage,
        now: Moment,
    ) -> Result<Name, Refusal> {
        let (name, leaf) = self.anchors.identify(presented, usage, now)?;
        self.check_revocation(&leaf, now).await?;
        Ok(name)
    }

    /// Looks a certificate up in the list its address names, and loads the list when needed.
    async fn check_revocation(&self, leaf: &Certificate, now: Moment) -> Result<(), Refusal> {
        let Some(address) = &leaf.list else {
            return Err(Refusal::Untrusted(
                "certificate names no revocation list".to_owned(),
            ));
        };
        match self.lists.look_up(address, leaf, now) {
            Err(Refusal::NoFreshList(_)) => {}
            decided => return decided,
        }
        self.load_list(address, now).await?;
        self.lists.look_up(address, leaf, now)
    }

    /// Fetches one list and verifies that a trusted authority signed it.
    async fn load_list(&self, address: &ListAddress, now: Moment) -> Result<(), Refusal> {
        let ListAddress {
            authority,
            partition,
        } = address;
        let fetched = timeout(FETCH, self.source.revocation_list(authority, *partition)).await;
        let der = match fetched {
            Ok(Ok(der)) => der,
            Ok(Err(error)) => {
                let reason = format!("load {authority}/{partition}: {error}");
                return Err(Refusal::NoFreshList(reason));
            }
            Err(_) => {
                let reason = format!("{authority}/{partition} did not arrive in time");
                return Err(Refusal::NoFreshList(reason));
            }
        };
        let bundle = self.anchors.bundle();
        self.lists.replace(address, &der, &bundle, now)
    }

    /// Loads the newest bundle.
    ///
    /// # Errors
    ///
    /// Returns an error when it cannot be loaded or must not be used; the current one stays.
    pub async fn refresh_bundle(&self) -> Result<(), Refusal> {
        let signed = self.source.bundle().await?;
        self.anchors.replace(&signed)
    }

    /// Loads the newest version of every list in use.
    ///
    /// # Errors
    ///
    /// Returns an error that names every list that could not be loaded; the current ones stay.
    pub async fn refresh_lists(&self) -> Result<(), Refusal> {
        let mut failures = Vec::new();
        for address in self.lists.addresses() {
            match self.load_list(&address, Moment::now()).await {
                Ok(()) => {}
                Err(Refusal::NoFreshList(reason)) => failures.push(reason),
                Err(other) => failures.push(other.to_string()),
            }
        }
        if failures.is_empty() {
            Ok(())
        } else {
            Err(Refusal::NoFreshList(failures.join("; ")))
        }
    }

    /// Returns why trust material is out of date, or `None`. The component keeps working within
    /// the limits of K22 LLD 5 and reports the state.
    #[must_use]
    pub fn degraded(&self) -> Option<String> {
        self.degraded_at(Moment::now())
    }

    fn degraded_at(&self, now: Moment) -> Option<String> {
        let age = now.steady.duration_since(self.anchors.loaded());
        if age > 2 * BUNDLE_REFRESH {
            let loaded = Timestamp::at(now.calendar - age);
            return Some(format!("trust bundle was last loaded at {loaded}"));
        }
        self.lists.outdated(2 * LIST_REFRESH, now)
    }
}

#[cfg(test)]
#[cfg(feature = "local-ca")]
mod tests;
