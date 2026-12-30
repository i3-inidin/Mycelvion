//! The unit as it runs in an installation, with stand-ins for the components around it.

use std::sync::Arc;
use std::time::Duration;

use k18_keys::api;
use mycelvion_callctx::Call;
use mycelvion_service::{Client, Input, Provider, Settings, run};
use mycelvion_trust::local_kernel::LocalKernel;
use serde_json::Value;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::join;
use tokio::net::{TcpListener, TcpStream};
use tokio::time::sleep;
use tokio_util::sync::CancellationToken;

use crate::postgres::TestDatabase;

/// The addresses of a running unit.
struct Addresses {
    server: String,
    health: String,
}

/// Returns an address that nobody uses.
async fn free() -> String {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    listener.local_addr().unwrap().to_string()
}

/// Runs the unit with its settings from the environment while a test looks at it.
async fn watch(database: &TestDatabase, look: impl AsyncFnOnce(&LocalKernel, &Addresses)) {
    let kernel = LocalKernel::start_in(database.installation()).await;
    let kernel = kernel.unwrap();
    let addresses = Addresses {
        server: free().await,
        health: free().await,
    };
    let mut values = database.settings();
    values.extend([
        ("INSTALLATION", "test".to_owned()),
        ("PROFILE", "development".to_owned()),
        ("LISTEN", addresses.server.clone()),
        ("HEALTH_LISTEN", addresses.health.clone()),
        ("ISSUER", "https://k02.test".to_owned()),
        ("K02_ADDRESS", kernel.revoked.address().to_owned()),
    ]);
    let settings = Settings::new("k18", move |name| {
        let name = name.strip_prefix("MYCELVION_K18_")?;
        let found = values.iter().find(|(other, _)| *other == name);
        found.map(|(_, value)| value.into())
    });
    let authority = Arc::clone(kernel.installation.authority());
    let unit = k18_keys::component().enrolled_by(move |name| {
        let authority = Arc::clone(&authority);
        Box::pin(async move { authority.identity(name.component()).await })
    });
    let stop = CancellationToken::new();
    let looking = async {
        look(&kernel, &addresses).await;
        stop.cancel();
    };
    let (ended, ()) = join!(run(unit, settings, stop.clone()), looking);
    ended.unwrap();
}

/// Waits until the health of the unit answers with a text.
async fn health_shows(addresses: &Addresses, wanted: &str) {
    let mut answer = String::new();
    for _ in 0..600 {
        if let Ok(mut stream) = TcpStream::connect(&addresses.health).await {
            let request = "GET /readyz HTTP/1.1\r\nhost: k18\r\nconnection: close\r\n\r\n";
            stream.write_all(request.as_bytes()).await.unwrap();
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

/// Returns the code of the answer to a question for the health of the key service.
async fn code(calls: &Client) -> String {
    let call = Call::start("operations");
    let answer = calls.call::<Value>(&call, "health", Input::new()).await;
    answer.unwrap_err().origin().code
}

#[tokio::test]
async fn the_unit_starts_from_its_settings() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |kernel, addresses| {
        health_shows(addresses, r#""ready":true"#).await;
        let url = format!("https://{}", addresses.server);
        let provider = Provider::new("k18", &url, api::CONTRACT).unwrap();
        let calls = kernel.installation.client("k13", provider).await.unwrap();
        assert_eq!(code(&calls).await, "k18.unavailable.not_built");
    });
    test.await;
}

#[tokio::test]
async fn the_unit_waits_for_its_database_and_is_not_ready_without_it() {
    let database = TestDatabase::new().await;
    database.lock_out().await;
    let test = watch(&database, async |_, addresses| {
        health_shows(addresses, "starting database").await;
        database.let_in().await;
        health_shows(addresses, r#""ready":true"#).await;
        database.lock_out().await;
        health_shows(addresses, r#""ready":false"#).await;
        database.let_in().await;
        health_shows(addresses, r#""ready":true"#).await;
    });
    test.await;
}
