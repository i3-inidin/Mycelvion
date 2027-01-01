//! What the unit reads in the evidence chain when it starts (K18 LLD 6.2).

use k18_keys::domain::destruction::Reason;
use k18_keys::domain::destruction_list::{End, Extent, Proven};
use mycelvion_callctx::Call;
use mycelvion_service::local_installation::catalogue;
use mycelvion_store::Type;
use mycelvion_trust::evidence::{self, Entry, Writer};
use mycelvion_trust::local_kernel::{LocalKernel, Written};
use mycelvion_wire::{Hash, Id, Timestamp};
use serde_json::{Value, json};

use crate::destruction::{PERSON, RING};
use crate::postgres::TestDatabase;
use crate::running::{watch, watch_in};

/// The key of the ring in the table.
const KEY: &str = "k13.person/p-01h2xcejqtf2nbrexx3vqjhp41-2026-standard";

const DESTROYED: &str = "k18.key.destroyed";

const LOCKED: &str = "k18.key.locked";

/// Returns the way of a unit of K18 into the evidence chain.
pub async fn writer(kernel: &LocalKernel, unit: &str) -> Writer {
    let provider = evidence::provider(kernel.chain.address()).unwrap();
    let calls = kernel.installation.client(unit, provider).await;
    Writer::new(unit, calls.unwrap(), catalogue("k18").unwrap()).unwrap()
}

/// Lets K18 have written an entry before this start.
async fn write(kernel: &LocalKernel, fields: Value) {
    let entry = Entry::new(DESTROYED, fields);
    let (writer, call) = (writer(kernel, "k18").await, Call::start("operations"));
    writer.write(&call, entry).await.unwrap();
}

/// Lets a unit have written an entry before this start, also one that K13 would refuse.
fn forge(kernel: &LocalKernel, unit: &str, kind: &str, fields: Value) {
    kernel.chain.forge(Written {
        source: unit.to_owned(),
        purpose: "operations".to_owned(),
        run: Id::generate().to_string(),
        kind: kind.to_owned(),
        version: if kind == DESTROYED { 2 } else { 1 },
        fields,
    });
}

/// Returns the fields of an entry about a version.
fn fields(version: &str, extent: Extent, reason: Reason) -> Value {
    let (key, number) = version.split_once('@').unwrap();
    let end = End {
        ring: Hash::sha256(key.as_bytes()),
        until: number.parse().unwrap(),
    };
    let destruction = Proven {
        certificate: Id::generate(),
        subject: extent,
        keys: vec![Hash::sha256(version.as_bytes())],
        end: (extent == Extent::Ring && reason.ends_data()).then_some(end),
        reason,
    };
    let mut fields = json!(destruction);
    fields["grade"] = json!("N2");
    fields
}

/// Returns the reference of the only version of a key.
async fn only(database: &TestDatabase, key: &str) -> String {
    let session = database.open().await;
    let known = "SELECT version FROM keys WHERE key = $1";
    let found = session.query_typed(known, &[(&key, Type::TEXT)]).await;
    let [version] = &found.unwrap()[..] else {
        panic!("not one version of {key}");
    };
    format!("{key}@{}", version.get::<_, i32>(0))
}

/// Lets K13 create the ring in the running unit.
async fn create_with(database: &TestDatabase) {
    let test = watch(database, async |unit| {
        unit.is_whole().await;
        let holder = json!({"holder": PERSON, "year": 2026, "retention": "standard"});
        let ring = json!({"purpose": "k13.person", "ring": holder});
        let k13 = unit.caller("k13").await;
        k13.post("/v1/keys", &ring).await.unwrap();
    });
    test.await;
}

#[tokio::test]
async fn the_unit_reads_every_epoch_of_the_chain() {
    let database = TestDatabase::new().await;
    create_with(&database).await;
    let kernel = LocalKernel::start_in(database.installation())
        .await
        .unwrap();
    let version = only(&database, KEY).await;
    let erased = fields(&version, Extent::Ring, Reason::DataSubjectErasure);
    write(&kernel, erased).await;
    kernel.chain.begin_epoch();
    let test = watch_in(kernel, &database, Vec::new(), async |unit| {
        unit.is_whole().await;
        let k13 = unit.caller("k13").await;
        let order = json!({"purpose": "k13.person", "ring": RING});
        let refused = k13.post("/v1/wrap", &order).await.unwrap_err();
        assert_eq!(refused, "k18.forbidden.state");
    });
    test.await;
}

#[tokio::test]
async fn an_entry_that_hides_what_was_destroyed_is_said_openly() {
    // The contract lets fields be missing. The first one says nothing about the keys, the second
    // one not up to which version the ring has ended.
    let nothing = json!({"certificate": Id::generate(), "grade": "N2"});
    let mut endless = fields(&format!("{KEY}@1"), Extent::Ring, Reason::RetentionEnd);
    endless.as_object_mut().unwrap().remove("until");
    for hidden in [nothing, endless] {
        let database = TestDatabase::new().await;
        let kernel = LocalKernel::start_in(database.installation())
            .await
            .unwrap();
        write(&kernel, hidden).await;
        let test = watch_in(kernel, &database, Vec::new(), async |unit| {
            unit.shows("of k13 cannot be read").await;
            unit.shows(r#""ready":true"#).await;
            let k02 = unit.caller("k02").await;
            let refused = k02.get("/v1/jwks/k02.access-token").await.unwrap_err();
            assert_eq!(refused, "k18.halted.evidence");
            k02.get("/v1/jwks/k13.checkpoint").await.unwrap();
        });
        test.await;
    }
}

#[tokio::test]
async fn nobody_has_a_key_destroyed_or_locked_through_the_chain() {
    type Says = fn(&str) -> Value;
    let erasure: Says = |version| fields(version, Extent::Ring, Reason::DataSubjectErasure);
    let data: Says = |version| fields(version, Extent::Key, Reason::Compromise);
    let lock: Says = |version| {
        let key = Hash::sha256(version.as_bytes());
        json!({"key": key, "at": Timestamp::now(), "reason": "halt"})
    };
    let token = "k02.access-token/post-quantum";
    let foreign = "this unit may not write the type";
    let never = "destroyed what k18 never does";
    for (unit, kind, key, says, reason) in [
        ("k18-installer", DESTROYED, KEY, erasure, foreign),
        ("k18-installer", LOCKED, token, lock, foreign),
        ("k18", DESTROYED, "k09.data/main", data, never),
    ] {
        let database = TestDatabase::new().await;
        // It was just in use, which is enough only while K13 says nothing. This is an answer.
        create_with(&database).await;
        let kernel = LocalKernel::start_in(database.installation())
            .await
            .unwrap();
        let version = only(&database, key).await;
        forge(&kernel, unit, kind, says(&version));
        let test = watch_in(kernel, &database, Vec::new(), async |unit| {
            unit.shows(reason).await;
            let k13 = unit.caller("k13").await;
            let order = json!({"purpose": "k13.person", "ring": RING});
            let refused = k13.post("/v1/wrap", &order).await.unwrap_err();
            assert_eq!(refused, "k18.halted.evidence");
            let k09 = unit.caller("k09").await;
            let order = json!({"purpose": "k09.data"});
            k09.post("/v1/wrap", &order).await.unwrap();
            assert_eq!(unit.kernel.chain.entries(kind).len(), 1);
        });
        test.await;
        let session = database.open().await;
        let locked = "SELECT version FROM keys WHERE locked_at IS NOT NULL";
        let locked = session.query_typed(locked, &[]).await.unwrap();
        assert!(locked.is_empty(), "{reason}");
    }
}

#[tokio::test]
async fn a_refusal_of_k13_is_not_silence() {
    let database = TestDatabase::new().await;
    // The database was just in use, which is enough while K13 does not answer.
    create_with(&database).await;
    let kernel = LocalKernel::start_in(database.installation())
        .await
        .unwrap();
    kernel.chain.fail(Some("forbidden.denied"));
    let test = watch_in(kernel, &database, Vec::new(), async |unit| {
        unit.has_compared().await;
        let k02 = unit.caller("k02").await;
        let refused = k02.get("/v1/jwks/k02.access-token").await.unwrap_err();
        assert_eq!(refused, "k18.halted.evidence");
    });
    test.await;
}
