//! What the unit reads in the evidence chain when it starts (K18 LLD 6.2).

use k18_keys::domain::destruction::Reason;
use k18_keys::domain::destruction_list::{Extent, Proven};
use mycelvion_callctx::Call;
use mycelvion_service::local_installation::catalogue;
use mycelvion_trust::evidence::{self, Entry, Writer};
use mycelvion_trust::local_kernel::LocalKernel;
use mycelvion_wire::{Hash, Id};
use serde_json::{Value, json};

use crate::destruction::{FIRST, PERSON, RING};
use crate::postgres::TestDatabase;
use crate::running::{watch, watch_in};

/// Returns the way of K18 into the evidence chain.
pub async fn writer(kernel: &LocalKernel) -> Writer {
    let provider = evidence::provider(kernel.chain.address()).unwrap();
    let calls = kernel.installation.client("k18", provider).await;
    Writer::new("k18", calls.unwrap(), catalogue("k18").unwrap()).unwrap()
}

/// Lets K18 have written an entry before this start.
async fn write(kernel: &LocalKernel, fields: Value) {
    let entry = Entry::new("k18.key.destroyed", fields);
    let (writer, call) = (writer(kernel).await, Call::start("operations"));
    writer.write(&call, entry).await.unwrap();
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
    let kernel = LocalKernel::start_in(database.installation()).await.unwrap();
    let destruction = Proven {
        certificate: Id::generate(),
        subject: Extent::Ring,
        keys: vec![Hash::sha256(FIRST.as_bytes())],
        reason: Reason::DataSubjectErasure,
    };
    let mut fields = json!(destruction);
    fields["grade"] = json!("N2");
    write(&kernel, fields).await;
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
    let database = TestDatabase::new().await;
    let kernel = LocalKernel::start_in(database.installation()).await.unwrap();
    let certificate = Id::generate();
    // The contract lets fields be missing, and this one says nothing about the keys.
    write(&kernel, json!({"certificate": certificate, "grade": "N2"})).await;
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
