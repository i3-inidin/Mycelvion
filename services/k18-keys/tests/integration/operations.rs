//! What components do with keys, over real connections.

use base64::Engine;
use base64::engine::general_purpose::{STANDARD, URL_SAFE_NO_PAD};
use mycelvion_jose_pq::{Algorithm, PublicKey};
use mycelvion_mldsa_mu::representative;
use mycelvion_trust::halt::Scope;
use mycelvion_wire::{Hash, KeyRef};
use serde_json::{Value, json};

use crate::caller::Caller;
use crate::postgres::TestDatabase;
use crate::running::{until, watch};

const PERSON: &str = "p-01h2xcejqtf2nbrexx3vqjhp41";
const OTHER: &str = "p-01h2xcejqtf2nbrexx3vqjhp42";

const MESSAGE: &[u8] = b"what is signed";

/// Returns what an algorithm signs, with its name in the contract.
fn input(key: &PublicKey) -> (&'static str, Value) {
    match key.algorithm() {
        Algorithm::Es256 => ("hash", json!(Hash::sha256(MESSAGE))),
        Algorithm::EdDsa => ("message", json!(URL_SAFE_NO_PAD.encode(MESSAGE))),
        _ => {
            let mu = representative(key.raw(), MESSAGE).unwrap();
            ("mu", json!(URL_SAFE_NO_PAD.encode(mu)))
        }
    }
}

/// Makes the order for a signature with all published keys of a purpose. The classical key comes
/// first, as its name does.
fn order(purpose: &str, keys: &[PublicKey]) -> Value {
    let mut order = json!({"purpose": purpose});
    let places = [("algorithm", "key"), ("additional", "additional_key")];
    for (key, (algorithm, name)) in keys.iter().zip(places) {
        let (field, input) = input(key);
        order[algorithm] = json!(key.algorithm());
        order[name] = json!(key.key_id());
        order[field] = input;
    }
    order
}

/// Returns the published keys of a purpose.
async fn keys(caller: &Caller, purpose: &str) -> Vec<PublicKey> {
    let keys = caller.keys(&format!("/v1/jwks/{purpose}")).await;
    keys.iter().cloned().collect()
}

/// Lets a component sign for a purpose, and checks every signature with the published keys.
async fn signs(caller: &Caller, purpose: &str, algorithms: &[Algorithm]) {
    let keys = keys(caller, purpose).await;
    let found: Vec<Algorithm> = keys.iter().map(PublicKey::algorithm).collect();
    assert_eq!(found, algorithms, "{purpose}");
    let signed = caller.post("/v1/sign", &order(purpose, &keys)).await;
    let signed = signed.unwrap();
    for (key, part) in keys.iter().zip([&signed, &signed["additional"]]) {
        assert_eq!(part["key"], key.key_id());
        let signature = part["signature"].as_str().unwrap();
        let signature = URL_SAFE_NO_PAD.decode(signature).unwrap();
        key.verify(MESSAGE, &signature).unwrap();
    }
}

/// Returns what the journal says about the calls of a component.
async fn journal(database: &TestDatabase, caller: &Caller) -> Vec<String> {
    let statement = format!(
        "SELECT entry FROM journal WHERE strpos(entry, '{}') > 0 ORDER BY sequence",
        caller.run
    );
    let session = database.open().await;
    let rows = session.query_typed(&statement, &[]).await.unwrap();
    let line = |text: &str| {
        let entry: Value = serde_json::from_str(text).unwrap();
        let part = |name: &str| entry[name].as_str().unwrap().to_owned();
        format!("{} {}", part("operation"), part("result"))
    };
    rows.iter().map(|row| line(row.get(0))).collect()
}

#[tokio::test]
async fn signatures_verify_with_the_published_keys() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let k19 = unit.caller("k19").await;
        signs(&k19, "k19.action-token", &[Algorithm::MlDsa65]).await;
        let k13 = unit.caller("k13").await;
        let checkpoint = [Algorithm::EdDsa, Algorithm::MlDsa65];
        signs(&k13, "k13.checkpoint", &checkpoint).await;
        let k11 = unit.caller("k11").await;
        let receipt = [Algorithm::Es256, Algorithm::MlDsa65];
        signs(&k11, "k11.receipt", &receipt).await;

        let order = order("k19.action-token", &keys(&k19, "k19.action-token").await);
        let k02 = unit.caller("k02").await;
        let refused = k02.post("/v1/sign", &order).await.unwrap_err();
        assert_eq!(refused, "k18.forbidden.rule");
        let entries = journal(&database, &k19).await;
        assert_eq!(entries, ["sign requested", "sign ok"]);
        assert_eq!(journal(&database, &k02).await, ["sign denied"]);
    });
    test.await;
}

#[tokio::test]
async fn a_data_key_opens_only_as_it_was_wrapped() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let k02 = unit.caller("k02").await;
        let order = json!({"purpose": "k02.data", "context": "sales"});
        let wrapped = k02.post("/v1/wrap", &order).await.unwrap();
        let open = |context: &str| {
            let (key, wrapped) = (&wrapped["key"], &wrapped["wrapped"]);
            json!({"key": key, "wrapped": wrapped, "context": context})
        };
        let opened = k02.post("/v1/unwrap", &open("sales")).await.unwrap();
        assert_eq!(opened["plaintext"], wrapped["plaintext"]);
        let data_key = opened["plaintext"].as_str().unwrap();
        assert_eq!(STANDARD.decode(data_key).unwrap().len(), 32);
        let elsewhere = k02.post("/v1/unwrap", &open("legal")).await;
        assert_eq!(elsewhere.unwrap_err(), "k18.invalid.request");

        let own = json!({"purpose": "k02.data", "data_key": data_key});
        let own = k02.post("/v1/wrap", &own).await.unwrap();
        assert_eq!(own.get("plaintext"), None, "the caller has it already");
        let k05 = unit.caller("k05").await;
        let refused = k05.post("/v1/wrap", &order).await.unwrap_err();
        assert_eq!(refused, "k18.forbidden.rule");

        let features = unit.caller("k18-features").await;
        let texts = json!({"purpose": "k18.data"});
        features.post("/v1/wrap", &texts).await.unwrap();
    });
    test.await;
}

#[tokio::test]
async fn a_ring_is_created_once() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let k13 = unit.caller("k13").await;
        let ring = format!("k13.person/{PERSON}/2026/standard");
        let wrap = json!({"purpose": "k13.person", "ring": ring});
        let missing = k13.post("/v1/wrap", &wrap).await.unwrap_err();
        assert_eq!(missing, "k18.invalid.not_found");

        let ring = json!({"holder": PERSON, "year": 2026, "retention": "standard"});
        let create = json!({"purpose": "k13.person", "ring": ring});
        let mut fraction = create.clone();
        fraction["ring"]["year"] = json!(2026.0);
        let refused = k13.post("/v1/keys", &fraction).await.unwrap_err();
        assert_eq!(refused, "k18.invalid.request");
        let created = k13.post("/v1/keys", &create).await.unwrap();
        let again = k13.post("/v1/keys", &create).await.unwrap_err();
        assert_eq!(again, "k18.conflict.exists");
        let name = created["ref"].as_str().unwrap();
        let path = format!("/v1/keys/{}", name.replace('/', "%2F"));
        assert_eq!(k13.get(&path).await.unwrap(), created);

        let wrapped = k13.post("/v1/wrap", &wrap).await.unwrap();
        assert_eq!(wrapped["key"], name);
        let unwrap = json!({"key": name, "wrapped": wrapped["wrapped"]});
        let opened = k13.post("/v1/unwrap", &unwrap).await.unwrap();
        assert_eq!(opened["plaintext"], wrapped["plaintext"]);
    });
    test.await;
}

#[tokio::test]
async fn only_its_person_opens_a_ring() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let k02 = unit.caller("k02").await;
        let alone = unit.caller("k12").await;
        let person = unit.caller("k12").await.acting_for(PERSON, &k02).await;
        let other = unit.caller("k12").await.acting_for(OTHER, &k02).await;

        let create = json!({"purpose": "k12.user", "ring": {"holder": PERSON}});
        for caller in [&alone, &other] {
            let refused = caller.post("/v1/keys", &create).await.unwrap_err();
            assert_eq!(refused, "k18.forbidden.rule");
        }
        person.post("/v1/keys", &create).await.unwrap();
        // Wrapping opens nothing, so it needs nobody.
        let wrap = json!({"purpose": "k12.user", "ring": format!("k12.user/{PERSON}")});
        let wrapped = alone.post("/v1/wrap", &wrap).await.unwrap();
        let unwrap = json!({"key": wrapped["key"], "wrapped": wrapped["wrapped"]});
        for caller in [&alone, &other] {
            let refused = caller.post("/v1/unwrap", &unwrap).await.unwrap_err();
            assert_eq!(refused, "k18.forbidden.rule");
        }
        let opened = person.post("/v1/unwrap", &unwrap).await.unwrap();
        assert_eq!(opened["plaintext"], wrapped["plaintext"]);

        // K15 learns what happened, and never for whom.
        let parts = [
            "mycelvion.k18.requests.duration",
            "unwrap",
            "k18.forbidden.rule",
        ];
        assert_eq!(unit.collector.missing("k18", &parts).await, [""; 0]);
        let reported = unit.collector.reported("k18");
        assert!(!reported.contains(PERSON) && !reported.contains(OTHER));
    });
    Box::pin(test).await;
}

#[tokio::test]
async fn a_halt_stops_everything_but_what_ends_it() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let halts = &unit.kernel.halts;
        let k19 = unit.caller("k19").await;
        let k14 = unit.caller("k14").await;
        let order = order("k19.action-token", &keys(&k19, "k19.action-token").await);
        let is_halted = async || {
            let answer = k19.post("/v1/sign", &order).await;
            answer.is_err_and(|code| code == "k18.halted.halt")
        };
        assert!(!is_halted().await);
        halts.set(&[(Scope::Installation, "")]);
        until(&is_halted).await;
        let release = [Algorithm::EdDsa, Algorithm::MlDsa65];
        signs(&k14, "k14.release", &release).await;

        // A key that is halted itself gets a successor and never signs again.
        let old = keys(&k19, "k19.action-token").await;
        let old = old[0].key_id();
        halts.set(&[(Scope::Key, old)]);
        let is_replaced = async || {
            let keys = keys(&k14, "k19.action-token").await;
            keys.iter().all(|key| key.key_id() != old) && !keys.is_empty()
        };
        until(is_replaced).await;
        halts.set(&[]);
        signs(&k19, "k19.action-token", &[Algorithm::MlDsa65]).await;
        let is_locked = async || {
            let answer = k19.post("/v1/sign", &order).await;
            answer.is_err_and(|code| code == "k18.forbidden.state")
        };
        until(is_locked).await;
    });
    test.await;
}

#[tokio::test]
async fn a_component_learns_what_counts_of_a_locked_key() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let k13 = unit.caller("k13").await;
        let keys = keys(&k13, "k13.checkpoint").await;
        let signed = k13.post("/v1/sign", &order("k13.checkpoint", &keys)).await;
        let signed = signed.unwrap();
        let parts = keys.iter().zip([&signed, &signed["additional"]]);
        let claims = parts.map(|(key, part)| {
            let input = match key.algorithm() {
                Algorithm::EdDsa => Hash::sha256(MESSAGE),
                _ => Hash::sha256(&representative(key.raw(), MESSAGE).unwrap()),
            };
            let signature = part["signature"].as_str().unwrap();
            let signature = URL_SAFE_NO_PAD.decode(signature).unwrap();
            json!({"key": key.key_id(), "input": input, "signature": Hash::sha256(&signature)})
        });
        let claims: Vec<Value> = claims.collect();

        unit.kernel.halts.set(&[(Scope::Key, keys[1].key_id())]);
        let path = "/v1/jwks/k13.checkpoint/locked";
        let is_locked = async || {
            let answer = k13.get(path).await.unwrap();
            answer["locked"][0].get("locked_at").is_some()
        };
        until(is_locked).await;
        let locked = k13.get(path).await.unwrap();
        assert_eq!(locked.get("keys"), None);
        let mut expected = json!(keys[1]);
        let members = expected.as_object_mut().unwrap();
        members.remove("x-mycelvion-state").unwrap();
        assert_eq!(locked["locked"][0]["key"], expected);

        let path = "/v1/signatures/confirm";
        let ask = |claims: &[Value]| json!({"purpose": "k13.checkpoint", "signatures": claims});
        let made = k13.post(path, &ask(&claims)).await.unwrap();
        assert_eq!(made["result"], "made");
        assert_eq!(made["journal"], signed["journal"]);
        let mut other = claims;
        other[0]["signature"] = other[1]["signature"].clone();
        let unknown = k13.post(path, &ask(&other)).await.unwrap();
        assert_eq!(unknown, json!({"result": "not_found"}));
        // An answer is no use of a key. Only signing has entries.
        let entries = journal(&database, &k13).await;
        assert_eq!(entries, ["sign requested", "sign ok"]);
    });
    test.await;
}

#[tokio::test]
async fn a_component_rotates_its_own_key() {
    let database = TestDatabase::new().await;
    let test = watch(&database, async |unit| {
        unit.is_whole().await;
        let k01 = unit.caller("k01").await;
        let create = json!({"purpose": "k01.edge-tls"});
        let first = k01.post("/v1/keys", &create).await.unwrap();
        let number = |key: &Value| {
            let key = KeyRef::parse(key["ref"].as_str().unwrap()).unwrap();
            key.version().unwrap()
        };
        // The minutes since 1970, as many as there were when this was written, or more.
        assert!(number(&first) > 29_800_000);
        let path = format!("/v1/keys/k01.edge-tls%2Fclassical@{}", number(&first));
        let next = k01.start(&format!("{path}/rotate")).await.unwrap();
        assert!(number(&next) > number(&first));
        let states = [first, k01.get(&path).await.unwrap(), next];
        let states = states.map(|key| key["state"].as_str().unwrap().to_owned());
        assert_eq!(states, ["active", "verify_only", "active"]);
    });
    test.await;
}

#[tokio::test]
async fn a_restart_finds_the_keys() {
    let database = TestDatabase::new().await;
    let mut seen = Vec::new();
    for _ in 0..2 {
        let test = watch(&database, async |unit| {
            unit.is_whole().await;
            let k02 = unit.caller("k02").await;
            seen.push(k02.get("/.well-known/jwks.json").await.unwrap());
        });
        test.await;
    }
    assert_eq!(seen[0], seen[1]);
    let keys = seen[0]["keys"].as_array().unwrap();
    assert!(keys.len() > 10, "{} keys", keys.len());
}
