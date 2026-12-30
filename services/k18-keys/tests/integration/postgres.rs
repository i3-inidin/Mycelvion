//! One PostgreSQL for all tests. It speaks only the TLS of an installation, and every test has a
//! database of its own in it.

use std::fs;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::sync::atomic::{AtomicU32, Ordering};
use std::time::Duration;

use k18_keys::adapters::database::{Access, Session, SignIn};
use mycelvion_identity::local_ca::LocalAuthority;
use mycelvion_service::local_installation::Installation;
use mycelvion_wire::Id;
use tokio::sync::OnceCell;
use tokio::time::sleep;

use crate::container::{Container, Plan};

/// The version that the installation uses.
const IMAGE: &str = "postgres:18.7-trixie@\
    sha256:6ffe8a1f493d046f17c6ba72238347d9b9c63bf90d1dd385ecee394942eaf8bc";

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

/// The running server.
struct Server {
    container: Container,
    authority: Arc<LocalAuthority>,
    password: String,
}

static SERVER: OnceCell<Server> = OnceCell::const_new();

impl Server {
    /// Starts the server and waits until it takes connections.
    async fn start() -> Self {
        let authority = LocalAuthority::new("test", "https://k22.test").unwrap();
        let files = authority.files("k18-database").unwrap();
        let password = Id::generate().to_string();
        let container = Container::start(&Plan {
            image: IMAGE,
            port: 5432,
            values: &[
                ("SERVER", &files.certificate),
                ("SERVER_KEY", &files.key),
                ("ANCHOR", &files.anchor),
                ("POSTGRES_PASSWORD", &password),
            ],
            script: SCRIPT,
        });
        let server = Self {
            container,
            authority,
            password,
        };
        let access = server.access(server.sign_in("postgres", &server.password));
        let access = access.await;
        for _ in 0..240 {
            if access.open().await.is_ok() {
                return server;
            }
            sleep(Duration::from_millis(250)).await;
        }
        panic!("{:?}", access.open().await.err());
    }

    /// Returns the way of a user into the database with the same name.
    fn sign_in(&self, user: &str, password: &str) -> SignIn {
        SignIn {
            address: self.container.address.clone(),
            server: "k18-database".to_owned(),
            name: user.to_owned(),
            user: user.to_owned(),
            password: password.into(),
        }
    }

    async fn access(&self, sign_in: SignIn) -> Arc<Access> {
        let identity = self.authority.identity("k18").await.unwrap();
        Arc::new(Access::new(sign_in, Arc::new(identity)))
    }

    /// Lets the administrator run statements, each on its own.
    async fn administer(&self, statements: &[String]) {
        let access = self.access(self.sign_in("postgres", &self.password)).await;
        let session = access.open().await.unwrap();
        for statement in statements {
            session.batch_execute(statement).await.unwrap();
        }
    }
}

/// An empty database, the user to whom it belongs, and the directory of the unit that uses it.
pub struct TestDatabase {
    server: &'static Server,
    name: String,
    password: String,
    /// Where the unit keeps its state.
    pub directory: PathBuf,
}

impl TestDatabase {
    /// Creates the database, and starts the server for the first one.
    pub async fn new() -> Self {
        static COUNT: AtomicU32 = AtomicU32::new(1);
        let server = SERVER.get_or_init(Server::start).await;
        let name = format!("test_{}", COUNT.fetch_add(1, Ordering::Relaxed));
        let password = Id::generate().to_string();
        let statements = [
            format!("CREATE ROLE {name} LOGIN PASSWORD '{password}'"),
            format!("CREATE DATABASE {name} OWNER {name}"),
        ];
        server.administer(&statements).await;
        let directory = Id::generate();
        let directory = PathBuf::from(env!("CARGO_TARGET_TMPDIR")).join(directory.as_str());
        fs::create_dir(&directory).unwrap();
        Self {
            server,
            name,
            password,
            directory,
        }
    }

    /// Returns how the unit signs in.
    pub fn sign_in(&self) -> SignIn {
        self.server.sign_in(&self.name, &self.password)
    }

    /// Returns the access of the unit, or one that a test has changed.
    pub async fn access(&self, sign_in: SignIn) -> Arc<Access> {
        self.server.access(sign_in).await
    }

    /// Opens a connection beside those of the unit.
    pub async fn open(&self) -> Session {
        self.access(self.sign_in()).await.open().await.unwrap()
    }

    /// Ends all connections and lets nobody in, as during an outage of the server.
    pub async fn lock_out(&self) {
        let name = &self.name;
        let statements = [
            format!("ALTER ROLE {name} CONNECTION LIMIT 0"),
            format!(
                "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = '{name}'"
            ),
        ];
        self.server.administer(&statements).await;
    }

    /// Ends the outage.
    pub async fn let_in(&self) {
        let statement = format!("ALTER ROLE {} CONNECTION LIMIT -1", self.name);
        self.server.administer(&[statement]).await;
    }

    /// Returns an installation with the authority that the server trusts.
    pub fn installation(&self) -> Installation {
        Installation::of(Arc::clone(&self.server.authority))
    }

    /// Returns the settings with which the unit finds the database and its directory. Every start
    /// finds what the one before has left there.
    pub fn settings(&self) -> Vec<(&'static str, String)> {
        let file = self.directory.join("password");
        fs::write(&file, &self.password).unwrap();
        let text = |path: &Path| path.to_str().unwrap().to_owned();
        vec![
            ("DATABASE_ADDRESS", self.server.container.address.clone()),
            ("DATABASE_NAME", self.name.clone()),
            ("DATABASE_USER", self.name.clone()),
            ("DATABASE_PASSWORD_FILE", text(&file)),
            ("STATE_DIR", text(&self.directory)),
        ]
    }
}
