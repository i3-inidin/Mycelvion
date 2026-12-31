//! The unit from its start to its end.

use k18_keys::api;
use mycelvion_callctx::Call;
use mycelvion_identity::local_ca::LocalAuthority;
use mycelvion_service::{Input, Provider};
use serde_json::{Value, json};
use tokio_util::sync::CancellationToken;

use crate::postgres::TestDatabase;
use crate::running::{unit, watch};

#[tokio::test]
async fn the_unit_starts_from_its_settings() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let provider = Provider::new("k18", &unit.address, api::CONTRACT).unwrap();
        let installation = &unit.kernel.installation;
        let calls = installation.client("k13", provider).await.unwrap();
        let call = Call::start("operations");
        let health: Value = calls.call(&call, "health", Input::new()).await.unwrap();
        let store = json!({"name": "test", "state": "ready",
            "capabilities": ["A256GCM", "ES256", "EdDSA", "ML-DSA-65"]});
        assert_eq!(health, json!({"state": "ready", "adapters": [store]}));
    });
    test.await;
}

#[tokio::test]
async fn the_unit_waits_for_its_database_and_is_not_ready_without_it() {
    let database = TestDatabase::new().await;
    database.lock_out().await;
    let missing = r#""waits_for":[{"component":"k18-database","code":"k18.halted.journal"}]"#;
    let test = watch(&database, async |unit| {
        unit.shows("starting database").await;
        unit.shows(missing).await;
        database.let_in().await;
        unit.shows(r#""ready":true"#).await;
        database.lock_out().await;
        unit.shows(missing).await;
        database.let_in().await;
        unit.shows(r#""ready":true"#).await;
    });
    test.await;
}

#[tokio::test]
async fn the_key_store_for_development_is_not_for_other_profiles() {
    for (store, expected) in [
        ("", "MYCELVION_K18_STORE is not set"),
        ("test", "MYCELVION_K18_STORE must be one of openbao"),
    ] {
        let values = [
            ("INSTALLATION", "test"),
            ("PROFILE", "standard"),
            ("LISTEN", "127.0.0.1:0"),
            ("HEALTH_LISTEN", "127.0.0.1:0"),
            ("STORE", store),
        ];
        let values = values.map(|(name, value)| (name, value.to_owned())).into();
        let authority = LocalAuthority::new("test", "https://k22.test").unwrap();
        let ended = unit(authority, values, CancellationToken::new()).await;
        let error = format!("{:?}", ended.unwrap_err());
        assert!(error.contains(expected), "{error}");
    }
}
