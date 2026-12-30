//! The parts of a unit that run beside its server.

use std::sync::{Arc, Mutex, MutexGuard, PoisonError};

use mycelvion_contract::Cause;
use tokio_util::sync::CancellationToken;
use tokio_util::task::TaskTracker;

use super::Failed;

/// The running parts. All copies stand for the same ones.
#[derive(Clone)]
pub(super) struct Parts {
    /// Cancelled when the unit has to end.
    stop: CancellationToken,
    /// Cancelled when the parts have to end, after the server.
    end: CancellationToken,
    running: TaskTracker,
    failure: Arc<Mutex<Option<Failed>>>,
}

impl Parts {
    /// Takes the token that ends the unit when a part fails.
    pub(super) fn new(stop: &CancellationToken) -> Self {
        Self {
            stop: stop.clone(),
            end: CancellationToken::new(),
            running: TaskTracker::new(),
            failure: Arc::default(),
        }
    }

    /// Runs a part until the unit ends. If it ends earlier, or panics, the unit ends.
    pub(super) fn start(
        &self,
        name: &'static str,
        part: impl Future<Output = Cause> + Send + 'static,
    ) {
        let watch = Watch {
            parts: self.clone(),
            name,
        };
        self.running.spawn(async move {
            let end = watch.parts.end.clone();
            if let Some(reason) = end.run_until_cancelled_owned(part).await {
                watch.parts.fail(name, reason);
            }
        });
    }

    /// Ends the unit because a part has ended. The first reason counts.
    fn fail(&self, name: &str, reason: Cause) {
        let what = format!("a part of the unit ended: {name}");
        self.kept().get_or_insert_with(|| Failed::new(what, reason));
        self.stop.cancel();
    }

    /// Ends all parts and waits for them.
    pub(super) async fn end(&self) {
        self.end.cancel();
        self.running.close();
        self.running.wait().await;
    }

    /// Returns why a part ended before the unit.
    pub(super) fn failure(&self) -> Option<Failed> {
        self.kept().take()
    }

    fn kept(&self) -> MutexGuard<'_, Option<Failed>> {
        self.failure.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

/// Notices when a part ends without saying why, which is a panic.
struct Watch {
    parts: Parts,
    name: &'static str,
}

impl Drop for Watch {
    fn drop(&mut self) {
        if !self.parts.end.is_cancelled() {
            self.parts.fail(self.name, "it panicked".into());
        }
    }
}
