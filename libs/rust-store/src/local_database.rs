//! One PostgreSQL in a container for all tests of a process. It speaks only the TLS of an
//! installation, and every test has a database of its own in it. The module exists only behind the
//! feature `local-database`; a running installation has a server of its own.

use std::fs;
use std::path::Path;
use std::sync::Arc;
use std::sync::atomic::{AtomicU32, Ordering};
use std::time::Duration;

use mycelvion_contract::Cause;
use mycelvion_identity::local_ca::LocalAuthority;
use mycelvion_service::local_container::{Container, Network, Plan};
use mycelvion_service::local_installation::Installation;
use mycelvion_wire::Id;
use tokio::sync::OnceCell;
use tokio::time::{Instant, sleep};

use crate::access::SERVER as WORKLOAD;
use crate::{Access, Session, SignIn};

/// The port of the server in its container.
const PORT: u16 = 5432;

/// The version that the installation uses.
const IMAGE: &str = "postgres:18.7-trixie@\
    sha256:6ffe8a1f493d046f17c6ba72238347d9b9c63bf90d1dd385ecee394942eaf8bc";

/// Lets the server speak the TLS of an installation and nothing else.
const SCRIPT: &str = r#"
install -d -o postgres -m 700 /run/tls
printf %s "$SERVER" > /run/tls/server.crt
printf %s "$SERVER_KEY" > /run/tls/server.key
printf %s "$ANCHOR" > /run/tls/anchor.crt
echo 'local all all trust' > /run/tls/access.conf
echo 'hostssl all all all scram-sha-256 clientcert=verify-ca' >> /run/tls/access.conf
chown postgres /run/tls/*
chmod 600 /run/tls/*
docker-entrypoint.sh postgres -c ssl=on -c ssl_min_protocol_version=TLSv1.3 \
    -c ssl_groups=X25519MLKEM768 -c ssl_cert_file=/run/tls/server.crt \
    -c ssl_key_file=/run/tls/server.key -c ssl_ca_file=/run/tls/anchor.crt \
    -c hba_file=/run/tls/access.conf -c fsync=off &
"#;

/// The time in which a server whose container runs takes its first connection.
const START: Duration = Duration::from_mins(1);
/// The time between two attempts to get the first connection.
const PAUSE: Duration = Duration::from_millis(250);

/// The running server.
struct Server {
    container: Container,
    authority: Arc<LocalAuthority>,
    password: String,
}

/// It starts with the first test that needs it.
static RUNNING: OnceCell<Server> = OnceCell::const_new();

impl Server {
    /// Starts the server and waits until it takes connections.
    async fn start() -> Result<Self, Cause> {
        let authority = LocalAuthority::new("test", "https://k22.test")?;
        let files = authority.files(WORKLOAD)?;
        let password = Id::generate().to_string();
        let container = Container::start(&Plan {
            image: IMAGE,
            port: PORT,
            values: &[
                ("SERVER", &files.certificate),
                ("SERVER_KEY", &files.key),
                ("ANCHOR", &files.anchor),
                ("POSTGRES_PASSWORD", &password),
            ],
            script: SCRIPT,
        })?;
        let server = Self {
            container,
            authority,
            password,
        };
        let access = server.administrator().await?;
        let end = Instant::now() + START;
        while let Err(fault) = access.open().await {
            if Instant::now() >= end {
                return Err(fault.into());
            }
            sleep(PAUSE).await;
        }
        Ok(server)
    }

    /// Returns the way of a user into the database with the same name.
    fn sign_in(&self, user: &str, password: &str) -> SignIn {
        SignIn {
            address: self.container.address.clone(),
            server: WORKLOAD.to_owned(),
            name: user.to_owned(),
            user: user.to_owned(),
            password: password.into(),
        }
    }

    /// Prepares connections of a component.
    async fn access(&self, component: &str, sign_in: SignIn) -> Result<Access, Cause> {
        let identity = self.authority.identity(component).await?;
        Ok(Access::new(sign_in, Arc::new(identity)))
    }

    /// Prepares connections of the administrator.
    async fn administrator(&self) -> Result<Access, Cause> {
        let sign_in = self.sign_in("postgres", &self.password);
        self.access("k18", sign_in).await
    }

    /// Lets the administrator run statements, each on its own.
    async fn administer(&self, statements: &[String]) -> Result<(), Cause> {
        let session = self.administrator().await?.open().await?;
        for statement in statements {
            session.batch_execute(statement).await?;
        }
        Ok(())
    }
}

/// An empty database, and the user of a component to whom it belongs.
pub struct LocalDatabase {
    server: &'static Server,
    component: String,
    name: String,
    password: String,
}

impl LocalDatabase {
    /// Creates a database for a component such as `k18`, and starts the server for the first one.
    ///
    /// # Errors
    ///
    /// Returns why there is no server, or why it does not create the database.
    pub async fn new(component: &str) -> Result<Self, Cause> {
        static COUNT: AtomicU32 = AtomicU32::new(1);
        let server = RUNNING.get_or_try_init(Server::start).await?;
        let name = format!("test_{}", COUNT.fetch_add(1, Ordering::Relaxed));
        let password = Id::generate().to_string();
        let statements = [
            format!("CREATE ROLE {name} LOGIN PASSWORD '{password}'"),
            format!("CREATE DATABASE {name} OWNER {name}"),
        ];
        server.administer(&statements).await?;
        Ok(Self {
            server,
            component: component.to_owned(),
            name,
            password,
        })
    }

    /// Returns an installation with the authority that the server trusts.
    #[must_use]
    pub fn installation(&self) -> Installation {
        Installation::of(Arc::clone(&self.server.authority))
    }

    /// Returns how the component signs in.
    #[must_use]
    pub fn sign_in(&self) -> SignIn {
        self.server.sign_in(&self.name, &self.password)
    }

    /// Prepares connections of the component, which signs in as given: as it should, or in a way
    /// that a test has changed.
    ///
    /// # Errors
    ///
    /// Returns why the component gets no certificate.
    pub async fn access(&self, sign_in: SignIn) -> Result<Arc<Access>, Cause> {
        let access = self.server.access(&self.component, sign_in).await?;
        Ok(Arc::new(access))
    }

    /// Opens a connection beside those of the component.
    ///
    /// # Errors
    ///
    /// Returns why there is none.
    pub async fn open(&self) -> Result<Session, Cause> {
        Ok(self.access(self.sign_in()).await?.open().await?)
    }

    /// Returns the settings with which a unit of the component finds the database. The file with
    /// the password goes into the directory.
    ///
    /// # Errors
    ///
    /// Returns why the file cannot be written.
    pub fn settings(&self, directory: &Path) -> Result<Vec<(&'static str, String)>, Cause> {
        let file = directory.join(format!("{}.password", self.name));
        fs::write(&file, &self.password)?;
        let file = file.to_str().ok_or("the directory has no readable name")?;
        Ok(vec![
            ("DATABASE_ADDRESS", self.server.container.address.clone()),
            ("DATABASE_NAME", self.name.clone()),
            ("DATABASE_USER", self.name.clone()),
            ("DATABASE_PASSWORD_FILE", file.to_owned()),
        ])
    }

    /// Returns how the component signs in over a way of its own, which can end without a word, as if
    /// the server had lost its power. For everybody else the server goes on.
    ///
    /// # Errors
    ///
    /// Returns why there is no such way.
    pub fn vanishing(&self) -> Result<(SignIn, Network), Cause> {
        let way = self.server.container.join(PORT)?;
        let mut sign_in = self.sign_in();
        sign_in.address.clone_from(&way.address);
        Ok((sign_in, way))
    }

    /// Makes a copy of the database as it is now, which ends all connections. There is one copy;
    /// it can be put back again and again.
    ///
    /// # Errors
    ///
    /// Returns why the server does not do it.
    pub async fn back_up(&self) -> Result<(), Cause> {
        let name = &self.name;
        self.lock_out().await?;
        let copy = format!("CREATE DATABASE {name}_copy TEMPLATE {name}");
        self.server.administer(&[copy]).await?;
        self.let_in().await
    }

    /// Puts the copy in the place of the database, which ends all connections. What was written
    /// since [`back_up`](Self::back_up) is lost.
    ///
    /// # Errors
    ///
    /// Returns why the server does not do it.
    pub async fn put_back(&self) -> Result<(), Cause> {
        let name = &self.name;
        self.lock_out().await?;
        let statements = [
            format!("DROP DATABASE {name}"),
            format!("CREATE DATABASE {name} OWNER {name} TEMPLATE {name}_copy"),
        ];
        self.server.administer(&statements).await?;
        self.let_in().await
    }

    /// Ends all connections and lets nobody in, as during an outage of the server.
    ///
    /// # Errors
    ///
    /// Returns why the server does not do it.
    pub async fn lock_out(&self) -> Result<(), Cause> {
        let name = &self.name;
        let statements = [
            format!("ALTER ROLE {name} CONNECTION LIMIT 0"),
            format!(
                "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = '{name}'"
            ),
        ];
        self.server.administer(&statements).await
    }

    /// Ends the outage.
    ///
    /// # Errors
    ///
    /// Returns why the server does not do it.
    pub async fn let_in(&self) -> Result<(), Cause> {
        let statement = format!("ALTER ROLE {} CONNECTION LIMIT -1", self.name);
        self.server.administer(&[statement]).await
    }
}
