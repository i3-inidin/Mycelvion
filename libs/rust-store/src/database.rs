//! The database of a unit. All its requests share one connection, on which the statements run one
//! after the other without waiting for an answer in between.

use std::sync::{Arc, PoisonError, RwLock};
use std::time::Duration;

use mycelvion_contract::{Cause, with_causes};
use mycelvion_service::Base;
use tokio::sync::Mutex;
use tokio::time::{Instant, sleep, timeout};
use tokio_postgres::types::{ToSql, Type};
use tokio_postgres::{Error, Row};
use tracing::{info, warn};

use crate::schema::migrate;
use crate::{Access, Fault, Session, SignIn, Step};

/// The time for a statement. They are all short, and somebody waits for each of them.
const ANSWER: Duration = Duration::from_secs(5);
/// The time after a failed attempt in which nobody else tries.
const PAUSE: Duration = Duration::from_secs(1);
/// The time between two signs of life.
const PULSE: Duration = Duration::from_secs(5);

/// A value for a statement with its type. The types save the question to the server.
pub type Parameter<'a> = (&'a (dyn ToSql + Sync), Type);

/// The database of a unit.
pub struct Database {
    access: Arc<Access>,
    shared: Mutex<Shared>,
    outage: RwLock<Option<String>>,
}

/// The shared connection, and when the last attempt to open it failed.
#[derive(Default)]
struct Shared {
    session: Option<Arc<Session>>,
    failed: Option<Instant>,
}

impl Database {
    /// Connects a unit with its database. The start waits until the database answers, and from then
    /// on the unit is ready only while it does. The given reason, e.g. `halted.journal`, is the
    /// error of the unit while the database is away. It names the server, so that the health of the
    /// unit says for whom it waits.
    ///
    /// # Errors
    ///
    /// Returns why the database cannot be used when waiting does not help.
    pub async fn start(
        base: &Base,
        sign_in: SignIn,
        steps: &[Step],
        away: &'static str,
    ) -> Result<Arc<Self>, Cause> {
        let (catalogue, server) = (Arc::clone(&base.catalogue), sign_in.server.clone());
        let access = Arc::new(Access::new(sign_in, Arc::clone(&base.identity)));
        let opened = base.wait_for("database", async || {
            let opened = Self::open(Arc::clone(&access), steps).await;
            opened.map_err(|fault| {
                let problem = fault.into_problem(&base.catalogue, away);
                problem.with_provider(&server).into()
            })
        });
        let database = Arc::new(opened.await?);
        base.run("database", Arc::clone(&database).watch());
        let watched = Arc::clone(&database);
        base.health.add("database", move || {
            let reason = watched.outage()?;
            let problem = catalogue.problem(away);
            Some(problem.with_provider(&server).because(reason))
        });
        Ok(database)
    }

    /// Connects and brings the schema to the version of the program.
    ///
    /// # Errors
    ///
    /// Returns what [`Access::open`] returns, or [`Fault::Defect`] when program and database do not
    /// fit together.
    pub async fn open(access: Arc<Access>, steps: &[Step]) -> Result<Self, Fault> {
        migrate(&access.open().await?, steps).await?;
        Ok(Self {
            access,
            shared: Mutex::default(),
            outage: RwLock::default(),
        })
    }

    /// Runs a statement and returns its rows. The statements of all requests run one after the
    /// other, so they have to be short; longer work opens a connection of its own.
    ///
    /// # Errors
    ///
    /// Returns [`Fault::Away`] also when the answer was lost. Then nobody knows whether the
    /// statement has changed something.
    pub async fn query(
        &self,
        statement: &str,
        values: &[Parameter<'_>],
    ) -> Result<Vec<Row>, Fault> {
        let session = self.session().await?;
        answered(session.query_typed(statement, values)).await
    }

    /// Runs a statement and returns how many rows it has changed.
    ///
    /// # Errors
    ///
    /// Returns the same as [`Self::query`].
    pub async fn execute(&self, statement: &str, values: &[Parameter<'_>]) -> Result<u64, Fault> {
        let session = self.session().await?;
        answered(session.execute_typed(statement, values)).await
    }

    /// Returns what opens connections beside the shared one, for work that needs one for itself.
    #[must_use]
    pub fn access(&self) -> &Arc<Access> {
        &self.access
    }

    /// Returns the shared connection, or a new one when it is broken or old.
    ///
    /// # Errors
    ///
    /// Returns what [`Access::open`] returns.
    pub async fn session(&self) -> Result<Arc<Session>, Fault> {
        let mut shared = self.shared.lock().await;
        let usable = shared.session.as_ref().filter(|known| known.is_usable());
        if let Some(session) = usable {
            return Ok(Arc::clone(session));
        }
        // Whoever has waited for a failed attempt does not wait for another one.
        if shared.failed.is_some_and(|time| time.elapsed() < PAUSE) {
            return Err(Fault::Away("it could not be reached just now".into()));
        }
        let opened = self.access.open().await;
        shared.failed = opened.is_err().then(Instant::now);
        let session = Arc::new(opened?);
        shared.session = Some(Arc::clone(&session));
        Ok(session)
    }

    /// Asks the database for a sign of life again and again. It never ends by itself.
    pub async fn watch(self: Arc<Self>) -> Cause {
        loop {
            let answer = self.ask_for_life().await;
            self.note(answer.err().map(|fault| with_causes(&fault)));
            sleep(PULSE).await;
        }
    }

    /// Tells why the database could not be used at the last sign of life, or nothing.
    #[must_use]
    pub fn outage(&self) -> Option<String> {
        let known = self.outage.read().unwrap_or_else(PoisonError::into_inner);
        known.clone()
    }

    /// Asks for a sign of life. A connection without one is not used any more.
    async fn ask_for_life(&self) -> Result<(), Fault> {
        let session = self.session().await?;
        let answer = answered(session.check_connection()).await;
        if answer.is_err() {
            self.shared.lock().await.session = None;
        }
        answer
    }

    /// Keeps what the last sign of life was, and logs a change.
    fn note(&self, outage: Option<String>) {
        let mut known = self.outage.write().unwrap_or_else(PoisonError::into_inner);
        match (&*known, &outage) {
            (None, Some(error)) => warn!(error, "the database is away"),
            (Some(_), None) => info!("the database is back"),
            _ => {}
        }
        *known = outage;
    }
}

/// Waits for the answer to a statement on a session, but not for ever.
///
/// # Errors
///
/// Returns [`Fault::Away`] when no answer comes, and else what the database says.
pub async fn answered<T>(answer: impl Future<Output = Result<T, Error>>) -> Result<T, Fault> {
    within(ANSWER, answer).await
}

/// Waits for the answer to a statement for the given time.
pub(crate) async fn within<T>(
    limit: Duration,
    answer: impl Future<Output = Result<T, Error>>,
) -> Result<T, Fault> {
    match timeout(limit, answer).await {
        Ok(answer) => answer.map_err(Fault::from),
        Err(_) => Err(Fault::silent()),
    }
}
