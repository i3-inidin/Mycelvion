//! Single connections to a database. The server is known by a certificate of the installation, and
//! the unit by its certificate and a password.

use std::ops::Deref;
use std::pin::pin;
use std::sync::Arc;
use std::time::Duration;

use mycelvion_contract::with_causes;
use mycelvion_identity::Identity;
use mycelvion_service::Settings;
use tokio::time::{Instant, timeout};
use tokio_postgres::config::{ChannelBinding, SslMode};
use tokio_postgres::{Client, Config, Connection, Socket};
use tokio_util::sync::{CancellationToken, DropGuard};
use tracing::warn;

use crate::Fault;
use crate::secure::{Secured, Security};

/// The time for a connection with its handshake and the sign-in.
const CONNECT: Duration = Duration::from_secs(5);
/// The time in which the machine of the server has to answer a new connection. That does not depend
/// on how much the server has to do, and one packet may get lost.
const REACH: Duration = Duration::from_secs(2);
/// A connection ends when the machine of the server confirms nothing for this time, as after a loss
/// of its power. That needs Linux.
const SILENCE: Duration = Duration::from_secs(3);
/// The time between two questions to the machine of the server when nothing else is said.
const SIGNS: Duration = Duration::from_secs(1);
/// How many of these questions may stay without an answer.
const MISSED: u32 = 3;
/// A connection lives shorter than a certificate, so that a revoked one does not stay in use.
const LIFE: Duration = Duration::from_hours(1);
/// The time in which a connection that nobody has any more ends properly.
const FAREWELL: Duration = Duration::from_secs(5);

/// The name in the certificate of the server when nothing else is set.
pub(crate) const SERVER: &str = "k18-database";

/// The server ends what its client has forgotten, and within a minute a connection whose client is
/// gone: it may hold a lock that others wait for.
const OPTIONS: &str = "-c timezone=UTC -c statement_timeout=30000 \
    -c idle_in_transaction_session_timeout=30000 -c tcp_keepalives_idle=30 \
    -c tcp_keepalives_interval=10 -c tcp_keepalives_count=3";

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

impl SignIn {
    /// Reads the settings of a unit with a database. Their faults are in the settings afterwards.
    pub fn read(settings: &mut Settings) -> Self {
        let server = settings.optional("DATABASE_SERVER");
        let password = settings.file("DATABASE_PASSWORD_FILE");
        Self {
            address: settings.endpoint("DATABASE_ADDRESS"),
            server: server.unwrap_or_else(|| SERVER.to_owned()),
            name: settings.text("DATABASE_NAME"),
            user: settings.text("DATABASE_USER"),
            password: password.trim_ascii().to_vec(),
        }
    }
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
            .channel_binding(ChannelBinding::Disable)
            .connect_timeout(REACH)
            .tcp_user_timeout(SILENCE)
            .keepalives_idle(SIGNS)
            .keepalives_interval(SIGNS)
            .keepalives_retries(MISSED);
        Self {
            address: sign_in.address,
            server: sign_in.server,
            settings,
            identity,
        }
    }

    /// Opens a connection.
    ///
    /// # Errors
    ///
    /// Returns [`Fault::Away`] while the server cannot be reached or does not take connections, and
    /// [`Fault::Defect`] when it refuses the unit or is not the right one.
    pub async fn open(&self) -> Result<Session, Fault> {
        let opened = timeout(CONNECT, self.connect()).await;
        opened.unwrap_or_else(|_| Err(Fault::silent()))
    }

    async fn connect(&self) -> Result<Session, Fault> {
        let (host, port) = place(&self.address)
            .ok_or_else(|| Fault::Defect("its address is not of the form host:port".into()))?;
        let connector = self.identity.connector(&self.server);
        let security = Security(connector.map_err(|error| Fault::Defect(error.into()))?);
        let mut settings = self.settings.clone();
        settings.host(host).port(port);
        let (client, connection) = settings.connect(security).await?;
        let end = CancellationToken::new();
        tokio::spawn(carry(connection, end.clone()));
        Ok(Session {
            client,
            opened: Instant::now(),
            _end: end.drop_guard(),
        })
    }
}

/// Splits an address of the form host:port. An IPv6 address is in brackets there, and here not.
fn place(address: &str) -> Option<(&str, u16)> {
    let (host, port) = address.rsplit_once(':')?;
    let host = host.trim_start_matches('[').trim_end_matches(']');
    Some((host, port.parse().ok()?))
}

/// An open connection. It ends when nobody has it any more.
pub struct Session {
    client: Client,
    opened: Instant,
    _end: DropGuard,
}

impl Session {
    /// Reports whether the connection can take another statement.
    #[must_use]
    pub fn is_usable(&self) -> bool {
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
async fn carry(connection: Connection<Socket, Secured>, left: CancellationToken) {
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
