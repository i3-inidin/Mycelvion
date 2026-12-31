//! A unit that does nothing but send what is in its table.

use std::path::Path;
use std::sync::Arc;
use std::time::Duration;

use mycelvion_contract::Cause;
use mycelvion_events::{Outbox, TABLE};
use mycelvion_service::local_installation::generated_catalogue;
use mycelvion_service::{Base, Component, Parts, Server, Settings, run};
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_store::{Database, SignIn, Step};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::join;
use tokio::net::{TcpListener, TcpStream};
use tokio::time::sleep;
use tokio_util::sync::CancellationToken;

/// The events of the unit.
pub const EVENTS: &[u8] = include_bytes!("generated/k18.events.v1.json");

const STEPS: [Step; 1] = [("0001_outbox.sql", TABLE)];

/// Connects k18 with its database and with the transport.
async fn connect(base: &mut Base) -> Result<Server, Cause> {
    let sign_in = SignIn::read(&mut base.settings);
    let outbox = Outbox::new(base, EVENTS)?;
    base.settings.check()?;
    let database = Database::start(base, sign_in, &STEPS, "halted.provider").await?;
    outbox.start(base, database);
    let server = Server::new(Parts {
        catalogue: Arc::clone(&base.catalogue),
        provided: Vec::new(),
        verifier: None,
        gate: None,
        recorder: None,
    });
    Ok(server?)
}

/// Runs k18 while a test looks at its health.
pub async fn watch(
    database: &LocalDatabase,
    events: &[(&'static str, &str)],
    look: impl AsyncFnOnce(Report),
) -> Result<(), Cause> {
    let health = free().await;
    let directory = Path::new(env!("CARGO_TARGET_TMPDIR"));
    let mut values = database.settings(directory)?;
    let own = [
        ("INSTALLATION", "test"),
        ("PROFILE", "development"),
        ("LISTEN", "127.0.0.1:0"),
        ("HEALTH_LISTEN", health.as_str()),
    ];
    let own = own.iter().chain(events);
    values.extend(own.map(|(name, value)| (*name, (*value).to_owned())));
    let settings = Settings::new("k18", move |name| {
        let name = name.strip_prefix("MYCELVION_K18_")?;
        let found = values.iter().find(|(other, _)| *other == name);
        found.map(|(_, value)| value.into())
    });
    let catalogue = generated_catalogue("k18").leak().as_bytes();
    let authority = Arc::clone(database.installation().authority());
    let unit = Component::new("k18", "1.0.0", catalogue, connect).enrolled_by(move |name| {
        let authority = Arc::clone(&authority);
        Box::pin(async move { authority.identity(name.component()).await })
    });
    let stop = CancellationToken::new();
    let looking = async {
        look(Report(health)).await;
        stop.cancel();
    };
    let (ended, ()) = join!(run(unit, settings, stop.clone()), looking);
    ended
}

/// Returns an address on which nobody listens.
pub async fn free() -> String {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    listener.local_addr().unwrap().to_string()
}

/// The health report of a running unit.
pub struct Report(String);

impl Report {
    /// Waits until the report has a text.
    pub async fn shows(&self, wanted: &str) {
        self.becomes(wanted, true).await;
    }

    /// Waits until the report does not have a text any more.
    pub async fn loses(&self, unwanted: &str) {
        self.becomes(unwanted, false).await;
    }

    async fn becomes(&self, text: &str, is_there: bool) {
        let mut report = String::new();
        for _ in 0..600 {
            report = self.read().await.unwrap_or_default();
            if !report.is_empty() && report.contains(text) == is_there {
                return;
            }
            sleep(Duration::from_millis(50)).await;
        }
        panic!("{text}: wanted {is_there} in {report}");
    }

    /// Returns the report, or nothing before the unit answers.
    async fn read(&self) -> Option<String> {
        let mut stream = TcpStream::connect(&self.0).await.ok()?;
        let request = b"GET /readyz HTTP/1.1\r\nhost: unit\r\nconnection: close\r\n\r\n";
        stream.write_all(request).await.ok()?;
        let mut report = String::new();
        stream.read_to_string(&mut report).await.ok()?;
        Some(report)
    }
}
