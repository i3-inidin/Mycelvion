//! The unit as it runs in an installation, with stand-ins for the components around it.

use std::fs;
use std::future::ready;
use std::path::Path;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use bytes::Bytes;
use http::{Request as Sent, StatusCode};
use http_body_util::{BodyExt, Full};
use k20_guardian::adapters::ledger;
use k20_guardian::api::{self, proxy};
use mycelvion_callctx::Call;
use mycelvion_contract::{Catalogue, Cause};
use mycelvion_identity::Transport;
use mycelvion_jose_pq::Algorithm;
use mycelvion_service::local_installation::{Installation, catalogue};
use mycelvion_service::{
    Answer, Client, Input, Outcome, Provided, Provider, Request, Server, Settings, run,
};
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_trust::local_kernel::{KeyService, LocalKernel, parts};
use mycelvion_wire::{Id, Timestamp};
use serde_json::{Value, json};
use tokio::join;
use tokio::net::TcpListener;
use tokio::time::sleep;
use tokio_util::sync::CancellationToken;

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
    /// Plays K19.
    pub ledger: Ledger,
    /// Plays the tool.
    pub tool: Target,
    /// The database of the unit.
    pub database: LocalDatabase,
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
}

impl Around {
    /// Starts all of them. There are no halts, and K11 has consumed the token of the payment.
    pub async fn start() -> Self {
        let database = LocalDatabase::new("k20").await.unwrap();
        let kernel = LocalKernel::start_in(database.installation()).await;
        let kernel = kernel.unwrap();
        let keys = KeyService::start(&kernel.installation).await.unwrap();
        let classical = Some(Algorithm::Es256);
        keys.keys.renew("k19.action-token", None).unwrap();
        keys.keys.renew("k11.receipt", classical).unwrap();
        let ledger = Ledger::start(&kernel.installation).await.unwrap();
        let tool = Target::start(Proof::default()).await;
        let configuration = document(&tool);
        Self {
            kernel,
            keys,
            ledger,
            tool,
            database,
            configuration,
        }
    }

    /// Runs the unit with its settings from the environment while the test looks at it.
    pub async fn watch(
        &self,
        configuration: &str,
        look: impl AsyncFnOnce(Unit),
    ) -> Result<(), Cause> {
        let [contracts, tool] = free().await?;
        let own = [
            ("INSTALLATION", "test"),
            ("PROFILE", "development"),
            ("LISTEN", &contracts),
            ("TOOL_LISTEN", &tool),
            ("HEALTH_LISTEN", "127.0.0.1:0"),
            ("CONFIGURATION_FILE", configuration),
            ("K13_ADDRESS", self.kernel.chain.address()),
            ("K14_ADDRESS", self.kernel.halts.address()),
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
        let provider = Provider::new("k20", &format!("https://{contracts}"), api::CONTRACT)?;
        let seen = Unit {
            calls: installation.client("k04", provider).await?,
            sender: Sender::new(installation, "k11-adapter-rest", &tool).await?,
            stranger: Sender::new(installation, "k06", &tool).await?,
        };
        let stop = CancellationToken::new();
        let looking = async {
            look(seen).await;
            stop.cancel();
        };
        let (ended, ()) = join!(run(unit, settings, stop.clone()), looking);
        ended
    }
}

/// Writes the document of a guardian before the tool, and returns the name of the file.
fn document(tool: &Target) -> String {
    let mut document: Value = serde_json::from_str(CONFIGURATION).unwrap();
    document["rest"]["address"] = json!(format!("https://{}/api/v2", tool.address));
    document["rest"]["trust_anchor"] = json!(tool.anchor);
    let name = format!("{}.json", Id::generate());
    let file = Path::new(env!("CARGO_TARGET_TMPDIR")).join(name);
    fs::write(&file, document.to_string()).unwrap();
    file.to_str().unwrap().to_owned()
}

/// Returns two addresses where nobody listens yet.
async fn free() -> Result<[String; 2], Cause> {
    let one = TcpListener::bind("127.0.0.1:0").await?;
    let other = TcpListener::bind("127.0.0.1:0").await?;
    Ok([
        one.local_addr()?.to_string(),
        other.local_addr()?.to_string(),
    ])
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

/// Plays K19: it says the same about every token.
pub struct Ledger {
    address: String,
    kept: Arc<Kept>,
}

struct Kept {
    catalogue: Arc<Catalogue>,
    says: Mutex<Result<Value, &'static str>>,
}

impl Ledger {
    async fn start(installation: &Installation) -> Result<Self, Cause> {
        let kept = Arc::new(Kept {
            catalogue: catalogue("k19")?,
            says: Mutex::new(Ok(json!({"state": "consumed"}))),
        });
        let tell = |kept: Arc<Kept>, request: Request| ready(kept.tell(&request));
        let provided = Provided::new(ledger::CONTRACT)?.handle("getTokenState", &kept, tell);
        let server = Server::new(parts("k19", provided)?)?;
        let address = installation.serve("k19", server).await?;
        Ok(Self { address, kept })
    }

    /// Changes what it says: a state with its reason, or an error such as `halted.evidence`.
    pub fn says(&self, state: Result<Value, &'static str>) {
        *self.kept.says.lock().unwrap() = state;
    }
}

impl Kept {
    fn tell(&self, request: &Request) -> Outcome {
        let says = self.says.lock().unwrap().clone();
        let mut state = says.map_err(|reason| self.catalogue.problem(reason))?;
        state["jti"] = json!(request.path("jti"));
        state["epoch"] = json!(1);
        state["expires"] = json!(Timestamp::now().after(Duration::from_mins(1)));
        Ok(Answer::json(StatusCode::OK, &state))
    }
}
