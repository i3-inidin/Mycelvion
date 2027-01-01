//! How long a list of prohibitions counts, and what an administrator learns about it.

use std::future::ready;
use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::Pending;
use mycelvion_contract::Problem;
use mycelvion_jose_pq::KeySet;
use mycelvion_service::local_installation::{Installation, catalogue};
use tokio::time::{Instant, advance, pause};

use super::{Rulebook, provider};
use crate::domain::detect::Detector;
use crate::domain::ports::KeySource;
use crate::domain::rulebook::Unfit;
use crate::domain::sample::{RuleSigner, prohibition};

/// Plays a K18 that publishes nothing.
struct NoKeys;

impl KeySource for NoKeys {
    fn of<'a>(&'a self, _: &'a str) -> Pending<'a, Result<Arc<KeySet>, Problem>> {
        let problem = catalogue("k20").unwrap().problem("halted.keys");
        Box::pin(ready(Err(problem)))
    }

    fn since<'a>(
        &'a self,
        purpose: &'a str,
        _: std::time::Instant,
    ) -> Pending<'a, Result<Arc<KeySet>, Problem>> {
        self.of(purpose)
    }
}

/// Returns a rulebook that knows nothing yet, in a time that only the test moves.
async fn rulebook() -> Rulebook {
    let installation = Installation::new().unwrap();
    let provider = provider("https://k11.test").unwrap();
    let calls = installation.client("k20", provider).await.unwrap();
    pause();
    let catalogue = catalogue("k20").unwrap();
    Rulebook::new(calls, Arc::new(NoKeys), Detector::new([]), catalogue)
}

#[tokio::test]
async fn a_list_counts_for_five_minutes() {
    let rulebook = rulebook().await;
    let nothing = "no current prohibitions from k11: no answer yet";
    assert_eq!(rulebook.outdated().unwrap(), nothing);
    assert_eq!(rulebook.notice(), None, "that is more than a notice");
    rulebook.take(RuleSigner::new().in_force(&[]), Instant::now());
    assert_eq!([rulebook.outdated(), rulebook.notice()], [None, None]);

    advance(Duration::from_secs(299)).await;
    rulebook.miss(&Unfit::NoBaseline);
    assert_eq!(rulebook.outdated(), None);
    let missing = "the prohibitions of the product are missing";
    assert_eq!(rulebook.notice().unwrap(), missing);
    advance(Duration::from_secs(1)).await;
    assert!(rulebook.outdated().unwrap().ends_with(missing));
    assert_eq!(rulebook.notice(), None);

    rulebook.take(RuleSigner::new().in_force(&[]), Instant::now());
    assert_eq!([rulebook.outdated(), rulebook.notice()], [None, None]);
}

#[tokio::test]
async fn a_prohibition_that_nobody_can_ask_is_a_notice() {
    let rulebook = rulebook().await;
    let rule = prohibition("default.unreadable", "allow := true");
    rulebook.take(RuleSigner::new().in_force(&[rule]), Instant::now());
    assert_eq!(rulebook.outdated(), None);
    let notice = rulebook.notice().unwrap();
    let expected = "default.unreadable@1: the module cannot be read";
    assert!(notice.starts_with(expected), "{notice}");
}
