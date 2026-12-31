//! `OpenBao` as key store: it serves every kind of key, and the whole unit works with it.

use std::fs;
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use http::Response;
use k18_keys::adapters::openbao::{OpenBao, Place, WORKLOAD};
use k18_keys::adapters::test_store::TestStore;
use k18_keys::domain::keys::Kind;
use k18_keys::domain::store::KeyStore;
use mycelvion_contract::with_causes;
use mycelvion_service::local_container::{Container, Plan};
use mycelvion_service::local_installation::{Installation, Script};
use mycelvion_wire::{Id, KeyRef};
use serde_json::{Value, json};
use tokio::time::sleep;

use crate::postgres::TestDatabase;
use crate::running::watch_with;
use crate::stores::{created, destroys, file, signs, wraps};

/// The version that the installation uses.
const IMAGE: &str = "openbao/openbao:2.7.4@\
    sha256:6e7c059d654591ae0bc342e9d86d7f8e8c63ecc3353d1b7ea9087da302969908";

/// What the unit may do there, as its operator sets it up.
const POLICY: &str = include_str!("../../src/adapters/openbao/policy.hcl");

/// Lets `OpenBao` speak the TLS of an installation, and prepares it as its operator does.
const SCRIPT: &str = r#"
mkdir /tmp/tls
printf %s "$SERVER" > /tmp/tls/server.crt
printf %s "$SERVER_KEY" > /tmp/tls/server.key
printf %s "$ANCHOR" > /tmp/tls/anchor.crt
cat > /tmp/tls/listener.hcl <<'END'
listener "tcp" {
  address = "0.0.0.0:8210"
  tls_min_version = "tls13"
  tls_key_exchange_preferences = ["X25519MLKEM768"]
  tls_cert_file = "/tmp/tls/server.crt"
  tls_key_file = "/tmp/tls/server.key"
  tls_require_and_verify_client_cert = true
  tls_client_ca_file = "/tmp/tls/anchor.crt"
}
END
export BAO_ADDR=http://127.0.0.1:8200 BAO_TOKEN=root
GODEBUG=tlsauth=pq,tlskex=pq bao server -dev -dev-no-store-token -dev-root-token-id=root \
    -config=/tmp/tls/listener.hcl -log-level=error &
until bao status > /dev/null; do sleep 0.1; done
bao secrets enable transit
printf %s "$POLICY" | bao policy write k18-keys -
bao token create -id="$TOKEN" -orphan -period=24h -policy=k18-keys -no-default-policy
"#;

/// An `OpenBao` with the certificate of the key store of an installation.
struct Program {
    container: Container,
    token: PathBuf,
}

impl Program {
    /// Starts it and waits until the token of the unit works.
    async fn start(installation: &Installation) -> Self {
        let files = installation.authority().files(WORKLOAD).unwrap();
        let token = Id::generate().to_string();
        let container = Container::start(&Plan {
            image: IMAGE,
            port: 8210,
            values: &[
                ("SERVER", &files.certificate),
                ("SERVER_KEY", &files.key),
                ("ANCHOR", &files.anchor),
                ("POLICY", POLICY),
                ("TOKEN", &token),
            ],
            script: SCRIPT,
        });
        let container = container.unwrap();
        let path = file();
        fs::write(&path, format!("{token}\n")).unwrap();
        let program = Self {
            container,
            token: path,
        };
        let store = program.store(installation).await;
        for _ in 0..240 {
            if store.check().await.is_ok() {
                return program;
            }
            sleep(Duration::from_millis(250)).await;
        }
        panic!("{:?}", store.check().await.err());
    }

    fn address(&self) -> String {
        format!("https://{}", self.container.address)
    }

    async fn store(&self, installation: &Installation) -> OpenBao {
        store(installation, self.address(), self.token.clone()).await
    }
}

/// Returns the key store at an address as the unit uses it.
async fn store(installation: &Installation, address: String, token: PathBuf) -> OpenBao {
    let identity = installation.identity("k18").await.unwrap();
    let place = Place {
        address,
        mount: "transit".to_owned(),
        token,
    };
    OpenBao::new(place, identity.transport(WORKLOAD).unwrap())
}

#[tokio::test]
async fn openbao_serves_every_kind_of_key() {
    let installation = Installation::new().unwrap();
    let program = Program::start(&installation).await;
    let store = program.store(&installation).await;
    signs(&store).await;
    wraps(&store).await;
    destroys(&store).await;
    let other = KeyRef::parse("k18.journal/es256@1").unwrap();
    let refused = store.create(&other, Kind::Wrapping).await.unwrap_err();
    let reason = with_causes(&refused);
    assert!(reason.contains("not the key that K18 needs"), "{reason}");
}

#[tokio::test]
async fn the_unit_works_with_openbao() {
    let database = TestDatabase::new().await;
    let program = Program::start(&database.installation()).await;
    let settings = vec![
        ("PROFILE", "standard".to_owned()),
        ("STORE", "openbao".to_owned()),
        ("K18_STORE_ADDRESS", program.address()),
        (
            "STORE_TOKEN_FILE",
            program.token.to_str().unwrap().to_owned(),
        ),
    ];
    let test = watch_with(&database, settings, async |unit| {
        unit.is_whole().await;
        let k02 = unit.caller("k02").await;
        let health = k02.get("/v1/health").await.unwrap();
        let store = json!({"name": "openbao", "state": "ready",
            "capabilities": ["A256GCM", "ES256", "EdDSA", "ML-DSA-65"]});
        assert_eq!(health, json!({"state": "ready", "adapters": [store]}));
        let order = json!({"purpose": "k02.data"});
        let wrapped = k02.post("/v1/wrap", &order).await.unwrap();
        let order = json!({"key": wrapped["key"], "wrapped": wrapped["wrapped"]});
        let opened = k02.post("/v1/unwrap", &order).await.unwrap();
        assert_eq!(opened["plaintext"], wrapped["plaintext"]);
    });
    test.await;
}

/// Returns a key store that answers everything alike, as long as its installation is there.
async fn played(status: u16, answer: &Value) -> (Installation, OpenBao) {
    let installation = Installation::new().unwrap();
    let text = answer.to_string();
    let played = installation.play(WORKLOAD, move |_| {
        let answer = Response::builder().status(status);
        answer.body(Script::of(&text)).unwrap()
    });
    let address = played.await.unwrap();
    let token = file();
    fs::write(&token, "not a token").unwrap();
    let store = store(&installation, address, token).await;
    (installation, store)
}

#[tokio::test]
async fn a_missing_engine_is_no_destroyed_key() {
    let elsewhere = TestStore::open(file()).unwrap();
    let key = created(&elsewhere, "k12.user/one", Kind::Wrapping).await;
    let (_there, missing) = played(404, &json!({"errors": []})).await;
    missing.destroy(&key).await.unwrap();
    let engine = "no handler for route \"transit/keys/one\". route entry not found.";
    for answer in [
        json!({"errors": [engine]}),
        json!({"errors": [""]}),
        json!({}),
        json!("<html>a proxy does not find it</html>"),
    ] {
        let (_there, other) = played(404, &answer).await;
        let refused = other.destroy(&key).await.unwrap_err();
        assert_eq!(refused.code(), "halted.store");
        assert!(with_causes(&refused).contains("404"), "{answer}");
    }
}

#[tokio::test]
async fn whatever_else_openbao_says_is_a_failure() {
    let sealed = json!({"errors": ["Vault is sealed"]});
    for (status, answer, expected) in [
        (503, sealed, "Vault is sealed"),
        (
            403,
            json!({"errors": ["permission denied"]}),
            "permission denied",
        ),
        (500, json!("out of order"), "500"),
        (200, json!({"data": {"ttl": "soon"}}), "no answer"),
        (200, json!("x".repeat(70_000)), "no answer"),
    ] {
        let (_there, store) = played(status, &answer).await;
        let refused = store.check().await.unwrap_err();
        assert_eq!(refused.code(), "halted.store");
        let reason = with_causes(&refused);
        assert!(reason.contains(expected), "{reason}");
    }
}

#[tokio::test]
async fn the_token_is_renewed_when_half_of_its_time_is_over() {
    static IS_RENEWED: AtomicBool = AtomicBool::new(false);
    let installation = Installation::new().unwrap();
    let played = installation.play(WORKLOAD, |request| {
        if request.uri().path() == "/v1/auth/token/renew-self" {
            IS_RENEWED.store(true, Ordering::Relaxed);
        }
        let token = json!({"ttl": 49, "creation_ttl": 100, "renewable": true});
        Response::new(Script::of(&json!({"data": token}).to_string()))
    });
    let address = played.await.unwrap();
    let token = file();
    let store = store(&installation, address, token.clone()).await;
    let refused = store.check().await.unwrap_err();
    let reason = with_causes(&refused);
    assert!(reason.contains("the file with the token"), "{reason}");
    assert!(!IS_RENEWED.load(Ordering::Relaxed));
    fs::write(&token, "a token").unwrap();
    store.check().await.unwrap();
    assert!(IS_RENEWED.load(Ordering::Relaxed));
}
