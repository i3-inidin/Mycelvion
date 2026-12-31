//! What becomes of the event about a block, and of its token, whatever happens to the database.

use std::sync::Arc;
use std::time::Duration;

use k20_guardian::adapters::blocks::Announcer;
use k20_guardian::domain::ports::{Blocks, Record};
use k20_guardian::domain::token::Claims;
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_wire::{EvidenceRef, Hash};
use serde_json::{Value, json};
use tokio::join;
use tokio::time::sleep;

use super::memory::{connected, instance, issued, older, refused};

/// What the memory says about a token that is used up.
const USED: Option<&str> = Some("token_invalid: used");

/// Returns what one instance of the guardian tells others with.
async fn announcer(local: &LocalDatabase) -> Arc<Announcer> {
    let database = connected(local).await;
    let announcer = Announcer::new(database, "spiffe://test/k20".to_owned(), "k20");
    Arc::new(announcer.unwrap())
}

fn entry() -> EvidenceRef {
    EvidenceRef {
        sequence: 7,
        hash: Hash::sha256(b"entry"),
    }
}

/// Tells others that a request was blocked.
async fn tell(announcer: &Announcer, claims: Option<&Claims>) {
    let record = Record {
        reason: "prohibited_content",
        check: "rules",
        token: claims.map(|claims| &claims.id),
        rules: &["no-iban@2".to_owned()],
    };
    announcer.tell(record, claims, &entry()).await;
}

/// Returns what the events say that wait for the transport.
async fn events(local: &LocalDatabase) -> Vec<Value> {
    let session = local.open().await.unwrap();
    let all = "SELECT data FROM outbox WHERE name = 'k20.blocked' ORDER BY sequence";
    let rows = session.query_typed(all, &[]).await.unwrap();
    let read = |text: &str| serde_json::from_str(text).unwrap();
    rows.iter().map(|row| read(row.get(0))).collect()
}

#[tokio::test]
async fn a_block_uses_up_the_token_and_says_that_nothing_was_sent() {
    let local = older().await;
    let (announcer, memory) = (announcer(&local).await, instance(&local).await);
    let token = issued();
    tell(&announcer, Some(&token.claims)).await;
    let expected = json!({
        "guardian": "k20", "protocol": "rest", "reason": "prohibited_content",
        "action": "payment.create", "token": token.claims.id, "nothing_sent": true,
        "rules": ["no-iban@2"], "evidence": entry(),
    });
    assert_eq!(events(&local).await, [expected]);
    assert_eq!(refused(&memory, &token).await.as_deref(), USED);

    tell(&announcer, Some(&token.claims)).await;
    let events = events(&local).await;
    assert_eq!(events[1]["nothing_sent"], false, "only the first knows");
    assert_eq!(announcer.notice(), None);
}

#[tokio::test]
async fn it_never_says_so_when_something_was_sent_or_nobody_knows() {
    let local = older().await;
    let (announcer_here, memory) = (announcer(&local).await, instance(&local).await);
    let sent = issued();
    assert_eq!(refused(&memory, &sent).await, None);
    let ended = |minutes: i64| {
        let mut claims = issued().claims;
        claims.expires = claims.issued_at - minutes * 60;
        claims.issued_at = claims.expires - 180;
        claims
    };
    for (claims, is_certain) in [(sent.claims, false), (ended(29), true), (ended(31), false)] {
        tell(&announcer_here, Some(&claims)).await;
        let events = events(&local).await;
        let last = events.last().unwrap();
        assert_eq!(last["token"], claims.id.as_str());
        assert_eq!(last["nothing_sent"], is_certain, "{claims:?}");
    }

    let younger = LocalDatabase::new("k20").await.unwrap();
    tell(&announcer(&younger).await, Some(&issued().claims)).await;
    assert_eq!(events(&younger).await[0]["nothing_sent"], false);
}

#[tokio::test]
async fn a_block_and_a_request_with_the_same_token_agree_who_was_first() {
    let local = older().await;
    let (announcer, memory) = (announcer(&local).await, instance(&local).await);
    for _ in 0..30 {
        let token = issued();
        let block = tell(&announcer, Some(&token.claims));
        let ((), refusal) = join!(block, refused(&memory, &token));
        let events = events(&local).await;
        let nothing_sent = &events.last().unwrap()["nothing_sent"];
        assert_eq!(*nothing_sent, refusal.is_some(), "{refusal:?}");
    }
}

#[tokio::test]
async fn a_block_without_a_valid_token_names_none() {
    let local = older().await;
    tell(&announcer(&local).await, None).await;
    let events = events(&local).await;
    assert_eq!(events.len(), 1);
    for member in ["token", "action", "agent", "nothing_sent"] {
        assert_eq!(events[0].get(member), None);
    }
}

#[tokio::test]
async fn events_wait_until_the_database_is_back() {
    let local = older().await;
    let (announcer, memory) = (announcer(&local).await, instance(&local).await);
    let token = issued();
    local.lock_out().await.unwrap();
    tell(&announcer, Some(&token.claims)).await;
    tell(&announcer, None).await;
    let notice = announcer.notice().unwrap();
    assert!(notice.starts_with("2 waiting for the database"), "{notice}");
    tokio::spawn(Arc::clone(&announcer).follow());
    local.let_in().await.unwrap();
    for _ in 0..600 {
        if announcer.notice().is_none() {
            let events = events(&local).await;
            assert_eq!(events.len(), 2);
            assert_eq!(events[0]["nothing_sent"], true);
            assert_eq!(refused(&memory, &token).await.as_deref(), USED);
            return;
        }
        sleep(Duration::from_millis(50)).await;
    }
    panic!("the events still wait: {:?}", announcer.notice());
}

#[tokio::test]
async fn an_event_that_nobody_could_read_does_not_hold_up_the_others() {
    let local = older().await;
    let announcer = announcer(&local).await;
    let mut claims = issued().claims;
    claims.action = "payment_create".to_owned();
    tell(&announcer, Some(&claims)).await;
    let notice = announcer.notice().unwrap();
    assert!(notice.starts_with("1 lost: "), "{notice}");
    assert!(notice.contains("/data/action"), "{notice}");
    tell(&announcer, Some(&issued().claims)).await;
    assert_eq!(events(&local).await.len(), 1);
}
