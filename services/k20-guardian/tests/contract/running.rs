//! The unit as it runs in an installation, with stand-ins for the components around it.

use std::fs;
use std::io;
use std::path::Path;
use std::sync::Arc;
use std::time::Duration;

use bytes::Bytes;
use http::header::CONTENT_LENGTH;
use http::{HeaderValue, Request as Sent, StatusCode};
use http_body_util::{BodyExt, Full};
use k20_guardian::adapters::memory::STEPS;
use k20_guardian::api::{self, proxy};
use k20_guardian::domain::rulebook::PURPOSE;
use mycelvion_callctx::Call;
use mycelvion_contract::Cause;
use mycelvion_identity::Transport;
use mycelvion_jose_pq::Algorithm;
use mycelvion_service::local_installation::{Collector, Installation, Reserved, run_while};
use mycelvion_service::{Client, Input, Provider, Settings, run};
use mycelvion_store::Database;
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_trust::local_kernel::{KeyService, LocalKernel};
use mycelvion_wire::Id;
use serde_json::{Value, json};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpStream;
use tokio::time::sleep;

use super::neighbours::{Neighbour, prohibition};
use super::target::{Proof, Target};

/// The document of the test installation.
const CONFIGURATION: &str = include_str!("../configuration.json");

/// The pause between two attempts, and how many there are before a test gives up.
const PAUSE: Duration = Duration::from_millis(20);
const ATTEMPTS: usize = 500;

/// The components around the unit.
pub struct Around {
    /// Plays K13 and K14.
    pub kernel: LocalKernel,
    /// Plays K18, with keys for K19 and K11.
    pub keys: KeyService,
    /// Plays K15.
    pub collector: Collector,
    /// Plays K11 when it is asked for its rules.
    pub rulebook: Neighbour,
    /// Plays K19.
    pub ledger: Neighbour,
    /// Plays the tool.
    pub tool: Target,
    /// The database of the unit.
    pub database: LocalDatabase,
    /// Where the event transport is. Nobody is there until a test starts one.
    pub events: String,
    /// The file with the document of the guardian before this tool.
    pub configuration: String,
}

/// The running unit, as others see it.
pub struct Unit {
    /// Calls its contract as K04.
    pub calls: Client,
    /// Sends requests to the tool as the adapter of K11.
    pub sender: Sender,
    /// Sends them as a component that may not.
    pub stranger: Sender,
    /// Where its health report is.
    health: String,
}

impl Around {
    /// Starts all of them. There are no halts, K11 has consumed every token, its only prohibition
    /// is silent about the payment, and the database of the unit is older than every token.
    pub async fn start() -> Self {
        let database = older().await;
        let kernel = LocalKernel::start_in(database.installation()).await;
        let kernel = kernel.unwrap();
        let keys = KeyService::start(&kernel.installation).await.unwrap();
        let classical = Some(Algorithm::Es256);
        keys.keys.renew("k19.action-token", None).unwrap();
        keys.keys.renew("k11.receipt", classical).unwrap();
        let edwards = Some(Algorithm::EdDsa);
        keys.keys.renew(PURPOSE, edwards).unwrap();
        let silent = "deny if input.parameters.amount_cents > 1000000";
        let silent = prohibition(&keys.keys, "baseline.silent", silent);
        let rulebook = Neighbour::rulebook(&kernel.installation, json!([silent]));
        let rulebook = rulebook.await.unwrap();
        let ledger = Neighbour::ledger(&kernel.installation).await.unwrap();
        let collector = kernel.installation.collect().await.unwrap();
        let tool = Target::start(Proof::default()).await;
        let configuration = document(&tool);
        Self {
            kernel,
            keys,
            collector,
            rulebook,
            ledger,
            tool,
            database,
            events: "127.0.0.1:1".to_owned(),
            configuration,
        }
    }

    /// Runs the unit with its settings from the environment while the test looks at it. A unit that
    /// ends before the test does is an error, and the reason is its own if it has one.
    pub async fn watch(
        &self,
        configuration: &str,
        look: impl AsyncFnOnce(Unit),
    ) -> Result<(), Cause> {
        let (contracts, tool) = (Reserved::new()?, Reserved::new()?);
        let health = Reserved::new()?;
        let own = [
            ("INSTALLATION", "test"),
            ("PROFILE", "development"),
            ("LISTEN", &contracts.address),
            ("TOOL_LISTEN", &tool.address),
            ("HEALTH_LISTEN", &health.address),
            ("CONFIGURATION_FILE", configuration),
            ("EVENTS_ADDRESS", &self.events),
            ("K11_ADDRESS", &self.rulebook.address),
            ("K13_ADDRESS", self.kernel.chain.address()),
            ("K14_ADDRESS", self.kernel.halts.address()),
            ("K15_COLLECTOR_ADDRESS", self.collector.address()),
            ("K18_ADDRESS", self.keys.address()),
            ("K19_ADDRESS", &self.ledger.address),
        ];
        let directory = Path::new(env!("CARGO_TARGET_TMPDIR"));
        let mut values = self.database.settings(directory)?;
        values.extend(own.map(|(name, value)| (name, value.to_owned())));
        let settings = Settings::new("k20", move |name| {
            let name = name.strip_prefix("MYCELVION_K20_")?;
            let found = values.iter().find(|(other, _)| *other == name);
            found.map(|(_, value)| value.into())
        });
        let installation = &self.kernel.installation;
        let authority = Arc::clone(installation.authority());
        let unit = k20_guardian::component().enrolled_by(move |name| {
            let authority = Arc::clone(&authority);
            Box::pin(async move { authority.identity(name.component()).await })
        });
        let address = format!("https://{}", contracts.address);
        let provider = Provider::new("k20", &address, api::CONTRACT)?;
        let seen = Unit {
            calls: installation.client("k04", provider).await?,
            sender: Sender::new(installation, "k11-adapter-rest", &tool.address).await?,
            stranger: Sender::new(installation, "k06", &tool.address).await?,
            health: health.address.clone(),
        };
        run_while(|stop| run(unit, settings, stop), look(seen)).await
    }
}

/// Returns a database with the tables of the unit that has begun an hour ago.
async fn older() -> LocalDatabase {
    let local = LocalDatabase::new("k20").await.unwrap();
    let access = local.access(local.sign_in()).await.unwrap();
    Database::open(access, &STEPS).await.unwrap();
    let earlier = "UPDATE beginning SET began = began - interval '1 hour'";
    let session = local.open().await.unwrap();
    session.batch_execute(earlier).await.unwrap();
    local
}

/// Writes the document of a guardian before the tool, and returns the name of the file. This tool
/// also sends mail.
fn document(tool: &Target) -> String {
    let mut document: Value = serde_json::from_str(CONFIGURATION).unwrap();
    let mailbox = json!({"name": "mail:support", "resource": "support", "area": "default"});
    document["targets"].as_array_mut().unwrap().push(mailbox);
    let route = json!({
        "action": "mail.send", "method": "POST", "path": "/mailboxes/{$target}/messages",
    });
    let routes = document["rest"]["routes"].as_array_mut();
    routes.unwrap().push(route);
    document["rest"]["address"] = json!(format!("https://{}/api/v2", tool.address));
    document["rest"]["trust_anchor"] = json!(tool.anchor);
    let name = format!("{}.json", Id::generate());
    let file = Path::new(env!("CARGO_TARGET_TMPDIR")).join(name);
    fs::write(&file, document.to_string()).unwrap();
    file.to_str().unwrap().to_owned()
}

impl Unit {
    /// Asks for a check until the answer has the expected code. The request lacks token and
    /// receipt, so that a unit which works says so.
    pub async fn answers(&self, expected: &str) {
        let call = Call::start("system.tool-call");
        let mut code = String::new();
        for _ in 0..ATTEMPTS {
            let answer = self.calls.call::<Value>(&call, "check", Input::new()).await;
            code = answer.unwrap_err().origin().code;
            if code == expected {
                return;
            }
            sleep(PAUSE).await;
        }
        panic!("the unit answers {code}, expected {expected}");
    }

    /// Waits until the unit works.
    pub async fn is_ready(&self) {
        self.answers("k20.invalid.request").await;
    }

    /// Waits until the health report has a text, or does not have it any more.
    pub async fn reports(&self, text: &str, is_there: bool) {
        let mut report = String::new();
        for _ in 0..ATTEMPTS {
            report = self.report().await.unwrap_or_default();
            if !report.is_empty() && report.contains(text) == is_there {
                return;
            }
            sleep(PAUSE).await;
        }
        panic!("{text}: wanted {is_there} in {report}");
    }

    async fn report(&self) -> io::Result<String> {
        let mut stream = TcpStream::connect(&self.health).await?;
        let request = b"GET /readyz HTTP/1.1\r\nhost: unit\r\nconnection: close\r\n\r\n";
        stream.write_all(request).await?;
        let mut report = String::new();
        stream.read_to_string(&mut report).await?;
        Ok(report)
    }
}

/// Sends requests to the tool with the certificate of one component.
pub struct Sender {
    transport: Transport,
    address: String,
}

/// What a sender gets back.
#[derive(Debug)]
pub struct Told {
    /// The status.
    pub status: StatusCode,
    /// The header with which the guardian says what became of the request.
    pub guardian: String,
    /// The body.
    pub body: Value,
}

impl Sender {
    async fn new(installation: &Installation, name: &str, address: &str) -> Result<Self, Cause> {
        let identity = installation.identity(name).await?;
        Ok(Self {
            transport: identity.transport("k20")?,
            address: address.to_owned(),
        })
    }

    /// Sends a request whose connection breaks before the whole body has arrived.
    pub async fn send_a_part(&self, mut request: Sent<Full<Bytes>>) {
        let address = format!("https://{}{}", self.address, request.uri());
        *request.uri_mut() = address.parse().unwrap();
        // The transport gives up as soon as it finds out that the body is shorter.
        let length = HeaderValue::from(100_000_u32);
        request.headers_mut().insert(CONTENT_LENGTH, length);
        let answer = self.transport.request(request).await;
        assert!(!answer.is_ok_and(|answer| answer.status().is_success()));
    }

    /// Sends a request as soon as the unit listens, and returns the answer.
    pub async fn send(&self, mut request: Sent<Full<Bytes>>) -> Told {
        let address = format!("https://{}{}", self.address, request.uri());
        *request.uri_mut() = address.parse().unwrap();
        let mut error = String::new();
        for _ in 0..ATTEMPTS {
            match self.transport.request(request.clone()).await {
                Ok(answer) => {
                    let (head, body) = answer.into_parts();
                    let body = body.collect().await.unwrap().to_bytes();
                    let guardian = head.headers[proxy::HEADER].to_str().unwrap();
                    return Told {
                        status: head.status,
                        guardian: guardian.to_owned(),
                        body: serde_json::from_slice(&body).unwrap(),
                    };
                }
                Err(failed) => error = failed.to_string(),
            }
            sleep(PAUSE).await;
        }
        panic!("no answer from {address}: {error}");
    }
}
