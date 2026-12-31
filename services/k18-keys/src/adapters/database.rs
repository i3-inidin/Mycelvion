//! The database of the unit (K18 LLD 1): how it is reached, and what its errors mean. The server is
//! known by a certificate of the installation, and the unit by its certificate and a password.

mod destructions;
mod journal;
mod keys;
mod schema;
mod sections;
mod secure;

use std::error::Error as _;
use std::io;
use std::ops::Deref;
use std::pin::pin;
use std::sync::{Arc, PoisonError, RwLock};
use std::time::Duration;

use mycelvion_contract::{Cause, with_causes};
use mycelvion_identity::{Identity, Refusal as Distrust};
use tokio::net::TcpStream;
use tokio::sync::Mutex;
use tokio::time::{Instant, sleep, timeout};
use tokio_postgres::config::{ChannelBinding, SslMode};
use tokio_postgres::types::{ToSql, Type};
use tokio_postgres::{Client, Config, Connection, Error};
use tokio_util::sync::{CancellationToken, DropGuard};
use tracing::{info, warn};

pub use journal::Entries;

use self::secure::{Secure, Secured};
use crate::domain::Refusal;

/// The time for a connection with its handshake and the sign-in.
const CONNECT: Duration = Duration::from_secs(5);
/// The time for a statement. They are all short, and somebody waits for each of them.
const ANSWER: Duration = Duration::from_secs(5);
/// A connection lives shorter than a certificate, so that a revoked one does not stay in use.
const LIFE: Duration = Duration::from_hours(1);
/// The time in which a connection that nobody has any more ends properly.
const FAREWELL: Duration = Duration::from_secs(5);
/// The time after a failed attempt in which nobody else tries.
const PAUSE: Duration = Duration::from_secs(1);
/// The time between two signs of life.
const PULSE: Duration = Duration::from_secs(5);

/// The server ends what its client has forgotten, and within a minute a connection whose client is
/// gone: it may hold a lock that others wait for.
const OPTIONS: &str = "-c timezone=UTC -c statement_timeout=30000 \
    -c idle_in_transaction_session_timeout=30000 -c tcp_keepalives_idle=30 \
    -c tcp_keepalives_interval=10 -c tcp_keepalives_count=3";

/// The classes of SQLSTATE that describe the state of the server and not a mistake of the program:
/// connection lost, transactions in each other's way, resources exhausted, shut down.
const PASSING: [&str; 5] = ["08", "40", "53", "57", "58"];

/// A value for a statement with its type.
type Parameter<'a> = (&'a (dyn ToSql + Sync), Type);

/// Where a database is and who signs in.
pub struct SignIn {
    /// The address of the server as host:port.
    pub address: String,
    /// The name in the certificate of the server.
    pub server: String,
    /// The name of the database.
    pub name: String,
    /// The user.
    pub user: String,
    /// The password of the user.
    pub password: Vec<u8>,
}

/// Opens connections to a database.
pub struct Access {
    address: String,
    server: String,
    settings: Config,
    identity: Arc<Identity>,
}

impl Access {
    /// Prepares connections of the component that has the identity.
    #[must_use]
    pub fn new(sign_in: SignIn, identity: Arc<Identity>) -> Self {
        let mut settings = Config::new();
        settings
            .dbname(sign_in.name)
            .user(sign_in.user)
            .password(sign_in.password)
            .application_name(identity.name().component())
            .options(OPTIONS)
            .ssl_mode(SslMode::Require)
            .channel_binding(ChannelBinding::Disable);
        Self {
            address: sign_in.address,
            server: sign_in.server,
            settings,
            identity,
        }
    }

    /// Returns the name in the certificate of the server.
    #[must_use]
    pub fn server(&self) -> &str {
        &self.server
    }

    /// Opens a connection.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal::Journal`] while the server cannot be reached or does not take
    /// connections, and [`Refusal::Defect`] when it refuses the unit or is not the right one.
    pub async fn open(&self) -> Result<Session, Refusal> {
        let opened = timeout(CONNECT, self.connect()).await;
        opened.unwrap_or_else(|_| Err(silent()))
    }

    async fn connect(&self) -> Result<Session, Refusal> {
        let failed = |error: io::Error| Refusal::Journal(error.into());
        let stream = TcpStream::connect(&self.address).await.map_err(failed)?;
        stream.set_nodelay(true).map_err(failed)?;
        let connector = self.identity.connector(&self.server);
        let host = self.address.rsplit_once(':').map(|(host, _)| host);
        let secure = Secure {
            connector: connector.map_err(|error| Refusal::Defect(error.into()))?,
            host: host.unwrap_or_default().to_owned(),
        };
        let connected = self.settings.connect_raw(stream, secure).await;
        let (client, connection) = connected.map_err(refusal)?;
        let end = CancellationToken::new();
        tokio::spawn(carry(connection, end.clone()));
        Ok(Session {
            client,
            opened: Instant::now(),
            _end: end.drop_guard(),
        })
    }
}

/// An open connection. It ends when nobody has it any more.
pub struct Session {
    client: Client,
    opened: Instant,
    _end: DropGuard,
}

impl Session {
    /// Reports whether the connection can take another statement.
    fn is_usable(&self) -> bool {
        !self.client.is_closed() && self.opened.elapsed() < LIFE
    }
}

impl Deref for Session {
    type Target = Client;

    fn deref(&self) -> &Client {
        &self.client
    }
}

/// Carries the messages of a connection until it breaks or nobody has it any more.
async fn carry(connection: Connection<TcpStream, Secured>, left: CancellationToken) {
    let mut connection = pin!(connection);
    let ended = tokio::select! {
        ended = &mut connection => ended,
        () = left.cancelled() => {
            timeout(FAREWELL, connection).await.unwrap_or(Ok(()))
        }
    };
    if let Err(error) = ended {
        let error = with_causes(&error);
        warn!(error, "connection to the database ended");
    }
}

/// The tables of the unit. All requests share one connection, on which many statements are under
/// way at the same time.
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
    /// Connects and brings the schema to the version of the program.
    ///
    /// # Errors
    ///
    /// Returns what [`Access::open`] returns, or [`Refusal::Defect`] when program and database do
    /// not fit together.
    pub async fn open(access: Arc<Access>) -> Result<Self, Refusal> {
        schema::migrate(&access.open().await?).await?;
        Ok(Self {
            access,
            shared: Mutex::default(),
            outage: RwLock::default(),
        })
    }

    /// Asks the database for a sign of life again and again. It never ends by itself.
    pub async fn watch(self: Arc<Self>) -> Cause {
        loop {
            let answer = self.ask_for_life().await;
            self.note(answer.err().map(|refusal| with_causes(&refusal)));
            sleep(PULSE).await;
        }
    }

    /// Asks for a sign of life. A connection without one is not used any more.
    async fn ask_for_life(&self) -> Result<(), Refusal> {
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

    /// Tells why the database cannot be used, or nothing when it can.
    #[must_use]
    pub fn outage(&self) -> Option<String> {
        let known = self.outage.read().unwrap_or_else(PoisonError::into_inner);
        known.clone()
    }

    /// Returns the shared connection, or a new one when it is broken or old.
    async fn session(&self) -> Result<Arc<Session>, Refusal> {
        let mut shared = self.shared.lock().await;
        let usable = shared.session.as_ref().filter(|known| known.is_usable());
        if let Some(session) = usable {
            return Ok(Arc::clone(session));
        }
        // Whoever has waited for a failed attempt does not wait for another one.
        if shared.failed.is_some_and(|time| time.elapsed() < PAUSE) {
            return Err(Refusal::Journal("it could not be reached just now".into()));
        }
        let opened = self.access.open().await;
        shared.failed = opened.is_err().then(Instant::now);
        let session = Arc::new(opened?);
        shared.session = Some(Arc::clone(&session));
        Ok(session)
    }
}

/// Waits for the answer to a statement, but not for ever.
async fn answered<T>(answer: impl Future<Output = Result<T, Error>>) -> Result<T, Refusal> {
    match timeout(ANSWER, answer).await {
        Ok(answer) => answer.map_err(refusal),
        Err(_) => Err(silent()),
    }
}

/// The refusal while the server says nothing.
fn silent() -> Refusal {
    Refusal::Journal("no answer in time".into())
}

/// Turns an error of the database into a refusal.
fn refusal(error: Error) -> Refusal {
    if can_pass(&error) {
        Refusal::Journal(error.into())
    } else {
        Refusal::Defect(error.into())
    }
}

/// Tells an error that can pass by itself from a mistake.
fn can_pass(error: &Error) -> bool {
    if let Some(state) = error.code() {
        let mut classes = PASSING.iter();
        return classes.any(|class| state.code().starts_with(class));
    }
    let Some(cause) = error.source() else {
        return error.is_closed();
    };
    match cause.downcast_ref::<Distrust>() {
        Some(distrust) => matches!(
            distrust,
            Distrust::Unreachable(_) | Distrust::NoFreshList(_)
        ),
        None => cause.is::<io::Error>(),
    }
}
