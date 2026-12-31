//! The prohibitions that K11 has put in force (contract k11.action.v1; K20 LLD 2, step 5). They are
//! read when the guardian starts and every minute after that. While K11 or K18 does not answer, the
//! last ones count for five minutes.

#[cfg(test)]
mod tests;

use std::error::Error;
use std::sync::{Arc, PoisonError, RwLock, RwLockReadGuard, RwLockWriteGuard};
use std::time::Duration;

use mycelvion_callctx::{Call, Pending};
use mycelvion_contract::{Catalogue, Cause, Problem, Unusable, with_causes};
use mycelvion_service::{Client, Input, Provider};
use tokio::task::spawn_blocking;
use tokio::time::{Instant, sleep};
use tracing::{error, info, warn};

use crate::domain::block::{Block, Reason};
use crate::domain::detect::Detector;
use crate::domain::ports::{KeySource, Prohibitions, Stop};
use crate::domain::rest::Asked;
use crate::domain::rulebook::{self, Book, Document, NoAnswer, Subject, Verdict};
use crate::domain::token::Token;

/// The interface of K11.
pub const CONTRACT: &[u8] = include_bytes!("generated/k11.action.v1.json");

/// Why the guardian asks: for its own checks, not for what a sender wants to do.
const PURPOSE: &str = "system.rulebook";
const TIMEOUT: Duration = Duration::from_secs(5);
/// The time between two lists.
const REFRESH: Duration = Duration::from_mins(1);
/// The time until K11 is asked again when it has given no list.
const PAUSE: Duration = Duration::from_secs(2);
/// A list of this age decides nothing any more: a new prohibition could be missing in it.
const MAX_AGE: Duration = Duration::from_mins(5);

/// Describes K11 for a client.
///
/// # Errors
///
/// Returns [`Unusable`] when the contract cannot be read.
pub fn provider(address: &str) -> Result<Provider, Unusable> {
    let provider = Provider::new("k11", address, CONTRACT)?;
    let provider = provider.failing_as("halted.rules");
    Ok(provider.refusing_as("halted.rules").within(TIMEOUT))
}

/// Knows the prohibitions in force and asks them about requests.
pub struct Rulebook {
    calls: Client,
    keys: Arc<dyn KeySource>,
    detector: Arc<Detector>,
    catalogue: Arc<Catalogue>,
    known: RwLock<Known>,
}

/// What is known about the prohibitions in force.
#[derive(Default)]
struct Known {
    /// The last list, and when K11 was asked for it.
    book: Option<(Arc<Book>, Instant)>,
    /// Why there is no newer one.
    failure: Option<String>,
}

impl Rulebook {
    /// Knows nothing yet, so that every request halts. The client is one for [`provider`].
    #[must_use]
    pub fn new(
        calls: Client,
        keys: Arc<dyn KeySource>,
        detector: Detector,
        catalogue: Arc<Catalogue>,
    ) -> Self {
        Self {
            calls,
            keys,
            detector: Arc::new(detector),
            catalogue,
            known: RwLock::default(),
        }
    }

    /// Asks K11 for a new list, and returns after which time to do so again.
    pub async fn renew(&self) -> Duration {
        let asked = Instant::now();
        match self.fetch().await {
            Ok(book) => {
                self.take(book, asked);
                REFRESH
            }
            Err(cause) => {
                self.miss(cause.as_ref());
                PAUSE
            }
        }
    }

    /// Keeps the list up to date, for the first time after a pause. It never ends by itself.
    pub async fn follow(self: Arc<Self>, mut pause: Duration) -> Cause {
        loop {
            sleep(pause).await;
            pause = self.renew().await;
        }
    }

    /// Tells why no prohibitions count, or nothing when they do.
    #[must_use]
    pub fn outdated(&self) -> Option<String> {
        self.read().current().err()
    }

    /// Tells what an administrator has to look at although the guardian still works: that the list
    /// is not renewed, and which prohibitions nobody can ask.
    #[must_use]
    pub fn notice(&self) -> Option<String> {
        let known = self.read();
        let book = known.current().ok()?;
        let unreadable = book.unreadable();
        let unreadable = unreadable.map(|(rule, cause)| format!("{rule}: {cause}"));
        let notes: Vec<_> = unreadable.chain(known.failure.clone()).collect();
        (!notes.is_empty()).then(|| notes.join("; "))
    }

    /// Gets the list from K11 and checks it with the keys that K18 publishes.
    async fn fetch(&self) -> Result<Book, Cause> {
        let call = Call::start(PURPOSE);
        let list = self.calls.call(&call, "listRuleDocuments", Input::new());
        let documents: Vec<Document> = list.await?;
        let keys = self.keys.of(rulebook::PURPOSE).await?;
        let checked = spawn_blocking(move || Book::new(documents, &keys)).await?;
        Ok(checked?)
    }

    /// Puts a list in the place of the last one.
    fn take(&self, book: Book, asked: Instant) {
        let mut known = self.write();
        let last = known.book.as_ref();
        let is_new = last.is_none_or(|(last, _)| !last.names().eq(book.names()));
        if is_new || known.failure.is_some() {
            let rules: Vec<_> = book.names().collect();
            info!(?rules, "prohibitions in force");
        }
        if is_new {
            for (rule, cause) in book.unreadable() {
                error!(rule, error = %cause, "a prohibition halts everything it is about");
            }
        }
        *known = Known {
            book: Some((Arc::new(book), asked)),
            failure: None,
        };
    }

    /// Keeps why there is no new list, and says it when the reason is another one than before.
    fn miss(&self, cause: &(dyn Error + 'static)) {
        let reason = with_causes(cause);
        let mut known = self.write();
        if known.failure.as_ref() != Some(&reason) {
            warn!(error = reason, "prohibitions not renewed");
        }
        known.failure = Some(reason);
    }

    fn read(&self) -> RwLockReadGuard<'_, Known> {
        self.known.read().unwrap_or_else(PoisonError::into_inner)
    }

    fn write(&self) -> RwLockWriteGuard<'_, Known> {
        self.known.write().unwrap_or_else(PoisonError::into_inner)
    }

    /// Asks the prohibitions in force on a thread of their own, because it can take its time.
    async fn ask(&self, asked: &Asked, token: &Token) -> Result<Verdict, Cause> {
        let book = self.read().current()?;
        let subject = Subject {
            action: Arc::clone(&asked.action),
            target: asked.target.name.clone(),
            parameters: asked.parameters.clone(),
            area: token.claims.area.clone(),
        };
        let detector = Arc::clone(&self.detector);
        let verdict = spawn_blocking(move || book.ask(&subject, &detector)).await;
        // Here the evaluator has broken off. What it says about that could quote the request.
        let verdict = verdict.map_err(|_| NoAnswer::Failed(None))?;
        Ok(verdict?)
    }
}

impl Known {
    /// Returns the list as long as it counts, or why none does.
    fn current(&self) -> Result<Arc<Book>, String> {
        if let Some((book, asked)) = &self.book
            && asked.elapsed() < MAX_AGE
        {
            return Ok(Arc::clone(book));
        }
        let reason = self.failure.as_deref().unwrap_or("no answer yet");
        Err(format!("no current prohibitions from k11: {reason}"))
    }
}

impl Prohibitions for Rulebook {
    fn check<'a>(
        &'a self,
        call: &'a Call,
        asked: &'a Asked,
        token: &'a Token,
    ) -> Pending<'a, Result<(), Stop>> {
        Box::pin(async move {
            let halted = |cause: Cause| self.catalogue.problem("halted.rules").because(cause);
            let verdict = self.ask(asked, token).await.map_err(halted)?;
            for (rule, cause) in &verdict.unanswered {
                let run = call.run.as_str();
                error!(run, rule, error = %cause, "a prohibition has no answer");
            }
            if !verdict.spoken.is_empty() {
                let mut block = Block::new(Reason::ProhibitedContent, "rules");
                block.rules = verdict.spoken;
                return Err(block.into());
            }
            match verdict.unanswered.first() {
                Some((rule, cause)) => Err(halted(format!("{rule}: {cause}").into()).into()),
                None => Ok(()),
            }
        })
    }
}
