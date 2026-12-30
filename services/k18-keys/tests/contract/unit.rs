//! The unit as it runs in an installation, with stand-ins for the components around it.

use std::sync::Arc;
use std::time::Duration;

use k18_keys::api;
use mycelvion_callctx::Call;
use mycelvion_contract::Cause;
use mycelvion_service::{Client, Input, Provider, Settings, run};
use mycelvion_trust::local_kernel::LocalKernel;
use serde_json::Value;
use tokio::join;
use tokio::net::TcpListener;
use tokio::time::sleep;
use tokio_util::sync::CancellationToken;

/// Runs the unit with its settings from the environment while the test looks at it.
async fn watch(kernel: &LocalKernel, address: &str, look: impl AsyncFnOnce()) -> Result<(), Cause> {
    let values = [
        ("INSTALLATION", "test"),
        ("PROFILE", "development"),
        ("LISTEN", address),
        ("HEALTH_LISTEN", "127.0.0.1:0"),
        ("ISSUER", "https://k02.test"),
        ("K02_ADDRESS", kernel.revoked.address()),
    ]
    .map(|(name, value)| (format!("MYCELVION_K18_{name}"), value.to_owned()));
    let settings = Settings::new("k18", move |name| {
        let found = values.iter().find(|(other, _)| other == name);
        found.map(|(_, value)| value.into())
    });
    let authority = Arc::clone(kernel.installation.authority());
    let unit = k18_keys::component().enrolled_by(move |name| {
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

/// Asks for the health of the key service until there is an answer with another code than that of
/// a missing connection.
async fn answer(calls: &Client) -> String {
    let call = Call::start("operations");
    for _ in 0..500 {
        let answer = calls.call::<Value>(&call, "health", Input::new()).await;
        let code = answer.unwrap_err().origin().code;
        if code.starts_with("k18.") {
            return code;
        }
        sleep(Duration::from_millis(20)).await;
    }
    panic!("the unit does not answer");
}

#[tokio::test]
async fn the_unit_starts_from_its_settings() {
    let kernel = LocalKernel::start().await.unwrap();
    let free = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = free.local_addr().unwrap().to_string();
    drop(free);
    let url = format!("https://{address}");
    let provider = Provider::new("k18", &url, api::CONTRACT).unwrap();
    let calls = kernel.installation.client("k13", provider).await.unwrap();
    let ended = watch(&kernel, &address, async || {
        assert_eq!(answer(&calls).await, "k18.unavailable.not_built");
    });
    ended.await.unwrap();
}
