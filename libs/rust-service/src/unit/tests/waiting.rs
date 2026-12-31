//! How long a start waits for other components.

use std::sync::Arc;
use std::time::Duration;

use mycelvion_identity::Refusal;
use tokio::time::Instant;
use tracing::subscriber;

use super::watched::Log;
use crate::unit::base::Patience;
use crate::unit::health::Health;
use crate::unit::log::lines;

/// Nobody starts a unit again because something else came an hour later, and its log stays readable.
#[tokio::test(start_paused = true)]
async fn a_unit_waits_for_as_long_as_it_takes() {
    let (log, begun) = (Log::default(), Instant::now());
    let writer = log.clone();
    let kept = lines("k09", "1.2.3", move || writer.clone()).unwrap();
    let _kept = subscriber::set_default(kept);
    let patience = Patience::new(Arc::new(Health::new("k09", "1.2.3")));
    let waited = patience.wait_for("k22", async || {
        if begun.elapsed() < Duration::from_hours(1) {
            return Err(Refusal::Unreachable("connection refused".to_owned()).into());
        }
        Ok(())
    });
    waited.await.unwrap();
    assert_eq!(log.lines().len(), 60, "not once a minute");
}
