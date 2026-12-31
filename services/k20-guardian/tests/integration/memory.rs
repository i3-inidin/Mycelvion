//! One use of every token, whoever asks and whatever happens to the database.

use std::sync::Arc;
use std::time::Duration;

use k20_guardian::adapters::memory::{STEPS, UsedTokens};
use k20_guardian::api;
use k20_guardian::domain::limits::Counts;
use k20_guardian::domain::ports::{Memory, Stop};
use k20_guardian::domain::token::Token;
use mycelvion_contract::Catalogue;
use mycelvion_store::Database;
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_wire::{Id, Timestamp};
use serde_json::json;
use tokio::task::JoinSet;
use tokio::time::sleep;

/// What the memory says about a token that has reached the tool, and when it does not know.
const USED: Option<&str> = Some("token_invalid: used");
const UNKNOWN: Option<&str> = Some("k20.halted.memory");

/// Lets a database have begun an hour earlier.
const EARLIER: &str = "UPDATE beginning SET began = began - interval '1 hour'";

/// Returns the database as one instance of the guardian sees it, with a connection of its own.
pub async fn connected(local: &LocalDatabase) -> Arc<Database> {
    let access = local.access(local.sign_in()).await.unwrap();
    Arc::new(Database::open(access, &STEPS).await.unwrap())
}

/// Returns the errors of the unit.
pub fn catalogue() -> Arc<Catalogue> {
    Arc::new(Catalogue::load("k20", api::ERRORS).unwrap())
}

/// Returns the memory of one instance of the guardian.
pub async fn instance(local: &LocalDatabase) -> Arc<UsedTokens> {
    instance_for(local, 24).await
}

/// Returns the same for an instance where requests count for so many hours.
pub async fn instance_for(local: &LocalDatabase, hours: i32) -> Arc<UsedTokens> {
    let database = connected(local).await;
    Arc::new(UsedTokens::new(database, catalogue(), hours))
}

/// Runs a statement beside the guardian.
pub async fn run(local: &LocalDatabase, statement: &str) {
    let session = local.open().await.unwrap();
    session.batch_execute(statement).await.unwrap();
}

/// Returns a database that has begun before every token.
pub async fn older() -> LocalDatabase {
    let local = LocalDatabase::new("k20").await.unwrap();
    instance(&local).await;
    run(&local, EARLIER).await;
    local
}

/// Returns a token that K19 has issued just now.
pub fn issued() -> Token {
    let now = Timestamp::now().time().unix_timestamp();
    let claims = json!({
        "jti": Id::generate(), "sub": "p-01h2xcejqtf2nbrexx3vqjhp41", "area": "default",
        "action": "payment.create",
        "tool": "erp-payments@3.2.0", "target": "erp:company-01", "mode": "write",
        "stp": {"tgt": "erp:company-01"}, "epoch": 1, "iat": now, "exp": now + 180,
    });
    Token {
        claims: serde_json::from_value(claims).unwrap(),
        key: String::new(),
    }
}

/// Uses a token for a request that reaches nobody, or returns why that is not allowed.
pub async fn refused(memory: &UsedTokens, token: &Token) -> Option<String> {
    counted(memory, token, &Counts::default()).await
}

/// Uses a token for a request that counts, or returns why that is not allowed.
pub async fn counted(memory: &UsedTokens, token: &Token, counts: &Counts) -> Option<String> {
    match memory.use_once(token, counts).await {
        Ok(()) => None,
        Err(Stop::Blocked(block)) => Some(block.to_string()),
        Err(Stop::Missing(problem)) => Some(problem.code().to_owned()),
    }
}

#[tokio::test]
async fn a_token_is_used_once_also_after_a_restart() {
    let local = older().await;
    let (memory, token) = (instance(&local).await, issued());
    assert_eq!(refused(&memory, &token).await, None);
    assert_eq!(refused(&memory, &token).await.as_deref(), USED);
    drop(memory);
    let restarted = instance(&local).await;
    assert_eq!(refused(&restarted, &token).await.as_deref(), USED);
    assert_eq!(refused(&restarted, &issued()).await, None);
}

#[tokio::test]
async fn one_of_many_requests_at_the_same_time_gets_through() {
    let local = older().await;
    let instances = [
        instance(&local).await,
        instance(&local).await,
        instance(&local).await,
    ];
    let token = Arc::new(issued());
    let mut requests = JoinSet::new();
    for number in 0..30 {
        let memory = Arc::clone(&instances[number % instances.len()]);
        let token = Arc::clone(&token);
        requests.spawn(async move { refused(&memory, &token).await });
    }
    let answers = requests.join_all().await;
    let through = answers.iter().filter(|answer| answer.is_none());
    assert_eq!(through.count(), 1);
    let used = answers.iter().filter(|answer| answer.as_deref() == USED);
    assert_eq!(used.count(), 29, "{answers:?}");
}

#[tokio::test]
async fn nobody_knows_about_tokens_from_before_the_beginning() {
    let local = LocalDatabase::new("k20").await.unwrap();
    let (memory, token) = (instance(&local).await, issued());
    assert_eq!(refused(&memory, &token).await.as_deref(), UNKNOWN);
    run(&local, EARLIER).await;
    assert_eq!(refused(&memory, &token).await, None);
    run(&local, "DELETE FROM beginning").await;
    assert_eq!(refused(&memory, &issued()).await.as_deref(), UNKNOWN);
}

#[tokio::test]
async fn nothing_passes_without_the_database() {
    let local = older().await;
    let (memory, token) = (instance(&local).await, issued());
    local.lock_out().await.unwrap();
    assert_eq!(refused(&memory, &token).await.as_deref(), UNKNOWN);
    local.let_in().await.unwrap();
    // For a second after a failed attempt nobody tries to connect.
    sleep(Duration::from_secs(2)).await;
    assert_eq!(refused(&memory, &token).await, None);
}

#[tokio::test]
async fn tokens_are_forgotten_an_hour_after_their_end() {
    let local = older().await;
    let ended = "INSERT INTO used_tokens (jti, expires) VALUES
        ('long ago', now() - interval '61 minutes'), ('lately', now() - interval '59 minutes')";
    run(&local, ended).await;
    tokio::spawn(instance(&local).await.forget());
    let session = local.open().await.unwrap();
    for _ in 0..100 {
        let rows = session.query_typed("SELECT jti FROM used_tokens", &[]);
        let rows = rows.await.unwrap();
        let left: Vec<String> = rows.iter().map(|row| row.get(0)).collect();
        if left == ["lately"] {
            return;
        }
        sleep(Duration::from_millis(50)).await;
    }
    panic!("the old token is still there");
}

#[tokio::test]
async fn it_is_known_when_nothing_is_forgotten() {
    let local = older().await;
    run(&local, "ALTER TABLE used_tokens RENAME TO other").await;
    let memory = instance(&local).await;
    assert_eq!(memory.failure(), None);
    tokio::spawn(Arc::clone(&memory).forget());
    for _ in 0..100 {
        let failure = memory.failure().unwrap_or_default();
        if failure.contains("used_tokens") {
            return;
        }
        sleep(Duration::from_millis(50)).await;
    }
    panic!("nobody learns of the failure");
}
