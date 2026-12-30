//! What happens while K22 cannot be reached, at times that have not come yet.

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use super::{Source, Trust};
use crate::anchors::{Moment, Usage};
use crate::local_ca::LocalAuthority;
use crate::{Pending, Refusal, SignedBundle};

const MINUTE: Duration = Duration::from_secs(60);

/// Passes on what an authority delivers until it is cut off.
struct Line {
    authority: Arc<LocalAuthority>,
    is_cut: AtomicBool,
}

impl Line {
    fn check(&self) -> Result<(), Refusal> {
        if self.is_cut.load(Ordering::Relaxed) {
            return Err(Refusal::Unreachable("cut off".to_owned()));
        }
        Ok(())
    }
}

impl Source for Line {
    fn bundle(&self) -> Pending<'_, SignedBundle> {
        Box::pin(async move {
            self.check()?;
            self.authority.bundle().await
        })
    }

    fn revocation_list<'a>(&'a self, authority: &'a str, partition: u16) -> Pending<'a, Vec<u8>> {
        Box::pin(async move {
            self.check()?;
            self.authority.revocation_list(authority, partition).await
        })
    }
}

fn after(duration: Duration) -> Moment {
    let now = Moment::now();
    Moment {
        calendar: now.calendar + duration,
        steady: now.steady + duration,
    }
}

#[tokio::test]
async fn without_a_fresh_list_only_known_peers_are_accepted() {
    let authority = LocalAuthority::new("test", "https://k22.test").unwrap();
    let line = Arc::new(Line {
        authority: Arc::clone(&authority),
        is_cut: AtomicBool::new(false),
    });
    let source: Arc<dyn Source> = Arc::<Line>::clone(&line);
    let trust = Trust::load("test", authority.bundle_key().unwrap(), source)
        .await
        .unwrap();
    let known = authority.identity("k09").await.unwrap();
    let unknown = authority.identity("k10").await.unwrap();
    let check = |peer: Vec<_>, now| {
        let trust = &trust;
        async move { trust.check_at(&peer, Usage::Client, now).await }
    };

    let name = check(known.presented(), Moment::now()).await.unwrap();
    assert_eq!(name, *known.name());
    assert_eq!(trust.degraded(), None);

    line.is_cut.store(true, Ordering::Relaxed);
    let reason = trust.degraded_at(after(30 * MINUTE)).unwrap();
    assert!(
        reason.starts_with("trust bundle was last loaded at"),
        "{reason}"
    );
    let later = after(120 * MINUTE);
    assert!(
        check(known.presented(), later).await.is_ok(),
        "a known peer"
    );
    let outcome = check(unknown.presented(), later).await;
    assert!(
        matches!(outcome, Err(Refusal::NoFreshList(_))),
        "{outcome:?}"
    );

    let outcome = check(known.presented(), after(25 * 60 * MINUTE)).await;
    assert!(matches!(outcome, Err(Refusal::Untrusted(_))), "{outcome:?}");
}

#[tokio::test]
async fn an_old_list_is_reported() {
    let authority = LocalAuthority::new("test", "https://k22.test").unwrap();
    let own = authority.identity("k13").await.unwrap();
    let peer = authority.identity("k09").await.unwrap();
    let trust = own.trust();
    trust.check(&peer.presented(), Usage::Client).await.unwrap();
    let reason = trust.degraded_at(after(15 * MINUTE)).unwrap();
    assert!(
        reason.starts_with("revocation list development/0 "),
        "{reason}"
    );
    trust.refresh_lists().await.unwrap();
    assert_eq!(trust.degraded(), None);
}
