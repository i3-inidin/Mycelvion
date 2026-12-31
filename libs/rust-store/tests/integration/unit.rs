//! A unit with a database, from its settings to its answers.

use std::path::Path;
use std::sync::Arc;
use std::time::Duration;

use http::StatusCode;
use mycelvion_callctx::Call;
use mycelvion_contract::{Catalogue, Cause, with_causes};
use mycelvion_service::local_installation::generated_catalogue;
use mycelvion_service::{
    Answer, Base, Client, Component, Input, Outcome, Parts, Provided, Provider, Request, Server,
    Settings, run,
};
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_store::{Database, SignIn, Step};
use serde_json::{Value, json};
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::join;
use tokio::net::{TcpListener, TcpStream};
use tokio::time::sleep;
use tokio_util::sync::CancellationToken;

/// A contract with one operation, which counts its requests.
const CONTRACT: &str = r#"{"contract": "k09.test.v1", "version": "0.1.0", "consumers": ["all"],
    "operations": [{"id": "count", "method": "GET", "path": "/v1/count",
        "security": [["mtls"]], "parameters": [], "request": null,
        "responses": {"200": {"application/json": "Count"}}}],
    "schemas": {"$defs": {"Count": {"type": "object"}}}}"#;

const STEPS: [Step; 1] = [(
    "0001_counter.sql",
    "CREATE TABLE counter (number bigint NOT NULL); INSERT INTO counter VALUES (0)",
)];

const COUNT: &str = "UPDATE counter SET number = number + 1 RETURNING number";

/// The error of the unit while its database is away.
const AWAY: &str = "halted.provider";

/// How the health of the unit says then for whom it waits.
const WAITS: &str = r#""waits_for":[{"component":"k18-database","code":"k09.halted.provider"}]"#;

/// What the operation needs.
struct Counter {
    database: Arc<Database>,
    catalogue: Arc<Catalogue>,
}

/// Counts a request.
async fn count(counter: Arc<Counter>, _: Request) -> Outcome {
    let rows = counter.database.query(COUNT, &[]).await;
    let rows = rows.map_err(|fault| fault.into_problem(&counter.catalogue, AWAY))?;
    let number: i64 = rows[0].get(0);
    Ok(Answer::json(StatusCode::OK, &json!({"number": number})))
}

/// Connects k09 with its database.
async fn connect(base: &mut Base) -> Result<Server, Cause> {
    let sign_in = SignIn::read(&mut base.settings);
    base.settings.check()?;
    let counter = Arc::new(Counter {
        database: Database::start(base, sign_in, &STEPS, AWAY).await?,
        catalogue: Arc::clone(&base.catalogue),
    });
    let provided = Provided::new(CONTRACT.as_bytes())?.handle("count", &counter, count);
    let server = Server::new(Parts {
        catalogue: Arc::clone(&base.catalogue),
        provided: vec![provided],
        verifier: None,
        gate: None,
        recorder: None,
    });
    Ok(server?)
}

/// Runs k09 with the given settings while the test looks at it.
async fn watch(
    database: &LocalDatabase,
    values: Vec<(&'static str, String)>,
    look: impl AsyncFnOnce(),
) -> Result<(), Cause> {
    let settings = Settings::new("k09", move |name| {
        let name = name.strip_prefix("MYCELVION_K09_")?;
        let found = values.iter().find(|(other, _)| *other == name);
        found.map(|(_, value)| value.into())
    });
    let catalogue = generated_catalogue("k09").leak().as_bytes();
    let authority = Arc::clone(database.installation().authority());
    let unit = Component::new("k09", "1.0.0", catalogue, connect).enrolled_by(move |name| {
        let authority = Arc::clone(&authority);
        Box::pin(async move { authority.identity(name.component()).await })
    });
    let stop = CancellationToken::new();
    let looking = async {
        look().await;
        stop.cancel();
    };
    let (ended, ()) = join!(run(unit, settings, stop.clone()), looking);
    ended
}

/// Returns an address on which nobody listens.
async fn free() -> String {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    listener.local_addr().unwrap().to_string()
}

/// Waits until the health of the unit shows a text.
async fn shows(health: &str, wanted: &str) {
    let mut answer = String::new();
    for _ in 0..600 {
        if let Ok(mut stream) = TcpStream::connect(health).await {
            let request = b"GET /readyz HTTP/1.1\r\nhost: unit\r\nconnection: close\r\n\r\n";
            stream.write_all(request).await.unwrap();
            answer.clear();
            stream.read_to_string(&mut answer).await.unwrap();
        }
        if answer.contains(wanted) {
            return;
        }
        sleep(Duration::from_millis(50)).await;
    }
    panic!("no {wanted} in {answer}");
}

/// Asks the unit for the next number, or returns the code of its error.
async fn next(calls: &Client) -> Result<i64, String> {
    let call = Call::start("operations");
    let answer: Result<Value, _> = calls.call(&call, "count", Input::new()).await;
    let answer = answer.map_err(|problem| problem.origin().code)?;
    Ok(answer["number"].as_i64().unwrap())
}

#[tokio::test]
async fn a_unit_waits_for_its_database_and_is_not_ready_without_it() {
    let database = LocalDatabase::new("k09").await.unwrap();
    let (address, health) = (free().await, free().await);
    let url = format!("https://{address}");
    let provider = Provider::new("k09", &url, CONTRACT.as_bytes()).unwrap();
    let installation = database.installation();
    let calls = installation.client("k05", provider).await.unwrap();
    let directory = Path::new(env!("CARGO_TARGET_TMPDIR"));
    let mut values = database.settings(directory).unwrap();
    values.extend([
        ("INSTALLATION", "test".to_owned()),
        ("PROFILE", "development".to_owned()),
        ("LISTEN", address),
        ("HEALTH_LISTEN", health.clone()),
    ]);
    database.lock_out().await.unwrap();
    let ended = watch(&database, values, async || {
        shows(&health, "starting database").await;
        shows(&health, WAITS).await;
        database.let_in().await.unwrap();
        shows(&health, r#""ready":true"#).await;
        assert_eq!(next(&calls).await, Ok(1));
        database.lock_out().await.unwrap();
        shows(&health, WAITS).await;
        assert_eq!(next(&calls).await, Err("k09.halted.provider".to_owned()));
        database.let_in().await.unwrap();
        shows(&health, r#""ready":true"#).await;
        assert_eq!(next(&calls).await, Ok(2));
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_unit_without_its_settings_does_not_start() {
    let database = LocalDatabase::new("k09").await.unwrap();
    let values = [
        ("INSTALLATION", "test"),
        ("PROFILE", "development"),
        ("LISTEN", "127.0.0.1:0"),
        ("HEALTH_LISTEN", "127.0.0.1:0"),
        ("DATABASE_ADDRESS", "k18-database"),
    ];
    let values = values.map(|(name, value)| (name, value.to_owned()));
    let ended = watch(&database, values.into(), async || {}).await;
    let reason = with_causes(ended.unwrap_err().as_ref());
    for fault in [
        "MYCELVION_K09_DATABASE_ADDRESS is not of the form host:port",
        "MYCELVION_K09_DATABASE_NAME is not set",
        "MYCELVION_K09_DATABASE_USER is not set",
        "MYCELVION_K09_DATABASE_PASSWORD_FILE is not set",
    ] {
        assert!(reason.contains(fault), "{fault} not in {reason}");
    }
}
