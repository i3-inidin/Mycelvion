//! A server that says nothing any more: it has vanished, or it hangs.

use std::future::pending;
use std::time::Duration;

use mycelvion_contract::with_causes;
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_store::{Database, Fault, Session, SignIn};
use tokio::io::copy_bidirectional;
use tokio::net::{TcpListener, TcpStream};
use tokio::time::{Instant, sleep};
use tokio::{join, select, spawn};
use tokio_util::sync::CancellationToken;

/// The bounds of the README, with a second for the machine of the tests.
const GONE: Duration = Duration::from_secs(5);
const UNREACHABLE: Duration = Duration::from_secs(3);
const STEP: Duration = Duration::from_secs(36);

/// Takes the lock under which the schema changes.
const LOCK: &str = "SELECT pg_advisory_lock(0x6d796365)";
const WAITING: &str = "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
    AND database = (SELECT oid FROM pg_database WHERE datname = current_database())";

#[tokio::test]
async fn a_server_that_vanishes_is_noticed() {
    let local = LocalDatabase::new("k09").await.unwrap();
    let (sign_in, way) = local.vanishing().unwrap();
    let access = local.access(sign_in).await.unwrap();
    let (busy, idle) = (access.open().await.unwrap(), access.open().await.unwrap());
    let cut = async {
        sleep(Duration::from_millis(500)).await;
        way.cut().unwrap();
        Instant::now()
    };
    // Nothing but the connection itself ends this statement before the server would.
    let (ended, began) = join!(busy.batch_execute("SELECT pg_sleep(25)"), cut);
    let fault = Fault::from(ended.unwrap_err());
    assert!(matches!(fault, Fault::Away(_)), "{fault:?}");
    assert!(began.elapsed() < GONE, "after {:?}", began.elapsed());
    sleep(Duration::from_secs(1)).await;
    assert!(!idle.is_usable(), "a connection without a question");
    let began = Instant::now();
    let fault = access.open().await.err().unwrap();
    assert!(matches!(fault, Fault::Away(_)), "{fault:?}");
    assert!(began.elapsed() < UNREACHABLE, "after {:?}", began.elapsed());
}

/// A connection on which nothing is said for a while does not end while the server lives.
#[tokio::test]
async fn slow_work_is_not_silence() {
    let local = LocalDatabase::new("k09").await.unwrap();
    let session = local.open().await.unwrap();
    session.batch_execute("SELECT pg_sleep(6)").await.unwrap();
}

#[tokio::test]
async fn the_start_does_not_wait_for_ever_for_a_server_that_hangs() {
    let local = LocalDatabase::new("k09").await.unwrap();
    let other = local.open().await.unwrap();
    other.batch_execute(LOCK).await.unwrap();
    let hang = CancellationToken::new();
    let sign_in = SignIn {
        address: relay(local.sign_in().address, hang.clone()).await,
        ..local.sign_in()
    };
    let access = local.access(sign_in).await.unwrap();
    let waits = async {
        while waiting(&other).await == 0 {
            sleep(Duration::from_millis(50)).await;
        }
        hang.cancel();
        Instant::now()
    };
    let (opened, began) = join!(Database::open(access, &[]), waits);
    let fault = opened.err().unwrap();
    let reason = with_causes(&fault);
    assert!(reason.ends_with("no answer in time"), "{reason}");
    assert!(began.elapsed() < STEP, "after {:?}", began.elapsed());
}

/// Counts the units that wait for the lock.
async fn waiting(session: &Session) -> i64 {
    let row = session.query_typed_one(WAITING, &[]).await.unwrap();
    row.get(0)
}

/// Stands between a unit and its server. While it hangs, the connections stay open, and nothing gets
/// through any more.
async fn relay(server: String, hang: CancellationToken) -> String {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = listener.local_addr().unwrap().to_string();
    spawn(async move {
        while let Ok((mut client, _)) = listener.accept().await {
            let (server, hang) = (server.clone(), hang.clone());
            spawn(async move {
                let mut server = TcpStream::connect(server).await.unwrap();
                select! {
                    _ = copy_bidirectional(&mut client, &mut server) => {}
                    () = hang.cancelled() => pending().await,
                }
            });
        }
    });
    address
}
