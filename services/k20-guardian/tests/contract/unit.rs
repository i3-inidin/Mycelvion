//! The unit as it runs in an installation, with stand-ins for the components around it.

use std::sync::Arc;
use std::time::Duration;

use k20_guardian::api;
use mycelvion_callctx::Call;
use mycelvion_contract::{Cause, with_causes};
use mycelvion_service::{Client, Input, Provider, Settings, run};
use mycelvion_trust::halt::Scope;
use mycelvion_trust::local_kernel::LocalKernel;
use serde_json::Value;
use tokio::join;
use tokio::net::TcpListener;
use tokio::time::sleep;
use tokio_util::sync::CancellationToken;

/// The document of the test installation.
const CONFIGURATION: &str = concat!(env!("CARGO_MANIFEST_DIR"), "/tests/configuration.json");

/// Runs the unit with its settings from the environment while the test looks at it.
async fn watch(
    kernel: &LocalKernel,
    configuration: &str,
    look: impl AsyncFnOnce(Client),
) -> Result<(), Cause> {
    let free = TcpListener::bind("127.0.0.1:0").await?;
    let address = free.local_addr()?.to_string();
    drop(free);
    let values = [
        ("INSTALLATION", "test"),
        ("PROFILE", "development"),
        ("LISTEN", &address),
        ("HEALTH_LISTEN", "127.0.0.1:0"),
        ("CONFIGURATION_FILE", configuration),
        ("K13_ADDRESS", kernel.chain.address()),
        ("K14_ADDRESS", kernel.halts.address()),
    ]
    .map(|(name, value)| (format!("MYCELVION_K20_{name}"), value.to_owned()));
    let settings = Settings::new("k20", move |name| {
        let found = values.iter().find(|(other, _)| other == name);
        found.map(|(_, value)| value.into())
    });
    let authority = Arc::clone(kernel.installation.authority());
    let unit = k20_guardian::component().enrolled_by(move |name| {
        let authority = Arc::clone(&authority);
        Box::pin(async move { authority.identity(name.component()).await })
    });
    let provider = Provider::new("k20", &format!("https://{address}"), api::CONTRACT)?;
    let calls = kernel.installation.client("k04", provider).await?;
    let stop = CancellationToken::new();
    let looking = async {
        look(calls).await;
        stop.cancel();
    };
    let (ended, ()) = join!(run(unit, settings, stop.clone()), looking);
    ended
}

/// Asks for a check until the answer has the expected code. The request lacks token and receipt, so
/// that a unit which works says so.
async fn eventually(calls: &Client, expected: &str) {
    let call = Call::start("system.tool-call");
    let mut code = String::new();
    for _ in 0..500 {
        let answer = calls.call::<Value>(&call, "check", Input::new()).await;
        code = answer.unwrap_err().origin().code;
        if code == expected {
            return;
        }
        sleep(Duration::from_millis(20)).await;
    }
    panic!("the unit answers {code}, expected {expected}");
}

#[tokio::test]
async fn the_unit_starts_from_its_settings_and_follows_halts() {
    let kernel = LocalKernel::start().await.unwrap();
    let ended = watch(&kernel, CONFIGURATION, async |calls| {
        eventually(&calls, "k20.invalid.request").await;
        kernel.halts.set(&[(Scope::Installation, "")]);
        eventually(&calls, "k20.halted.halt").await;
        kernel.halts.set(&[]);
        eventually(&calls, "k20.invalid.request").await;
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_guardian_without_a_valid_document_does_not_start() {
    let kernel = LocalKernel::start().await.unwrap();
    // Any file that is no document of a guardian.
    let other = concat!(env!("CARGO_MANIFEST_DIR"), "/unit.json");
    let ended = watch(&kernel, other, async |_| {}).await;
    let fault = with_causes(ended.unwrap_err().as_ref());
    assert!(
        fault.contains("the configuration of the guardian"),
        "{fault}"
    );
}
