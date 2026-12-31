//! What happens to work: when the component is full, when its caller has left, when it fails, and
//! when the unit ends.

use std::future::{Ready, ready};
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Duration;

use http::StatusCode;
use mycelvion_callctx::DEADLINE;
use mycelvion_service::local_installation::Installation;
use mycelvion_service::{Acceptors, Answer, Outcome, Parts, Provided, Request, Server, listen};
use mycelvion_wire::Timestamp;
use serde_json::json;
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::Notify;
use tokio::time::{sleep, timeout};
use tokio_util::sync::CancellationToken;

use crate::installation::{CONTRACT, catalogue};
use crate::requests::{code, get, parts, send, server};

/// Works until it is told to end.
#[derive(Default)]
struct Slow {
    begun: Notify,
    end: Notify,
    is_done: AtomicBool,
}

impl Slow {
    async fn work(self: Arc<Self>, _: Request) -> Outcome {
        self.begun.notify_one();
        self.end.notified().await;
        self.is_done.store(true, Ordering::Relaxed);
        Ok(Answer::json(StatusCode::OK, &json!({"text": "slow"})))
    }

    /// Returns a server that works on one request at a time.
    fn server(self: &Arc<Self>) -> Arc<Server> {
        let provided = Provided::new(CONTRACT).unwrap();
        let parts = Parts {
            provided: vec![provided.handle("readNote", self, Slow::work)],
            ..parts(&Arc::default())
        };
        Arc::new(Server::new(parts).unwrap().with_places(1))
    }

    /// Lets the work end and waits for it.
    async fn finish(&self) {
        self.end.notify_one();
        let done = async {
            while !self.is_done.load(Ordering::Relaxed) {
                sleep(Duration::from_millis(5)).await;
            }
        };
        timeout(Duration::from_secs(5), done).await.unwrap();
    }
}

#[tokio::test]
async fn a_full_component_refuses_at_once() {
    let slow = Arc::new(Slow::default());
    let server = slow.server();
    let working = Arc::clone(&server);
    let first = async move { code(&working, "k05", get("/v1/notes/1")).await };
    let first = tokio::spawn(first);
    slow.begun.notified().await;
    let second = send(&server, "k05", get("/v1/notes/2")).await.unwrap();
    assert_eq!(second.code(), "k09.unavailable.overloaded");
    assert_eq!(second.retry_after(), Some(Duration::from_secs(1)));
    slow.finish().await;
    assert_eq!(first.await.unwrap(), "");
}

#[tokio::test]
async fn work_goes_on_when_the_caller_waits_no_longer() {
    let slow = Arc::new(Slow::default());
    let mut message = get("/v1/notes/1");
    let soon = Timestamp::now()
        .after(Duration::from_millis(200))
        .to_string();
    message
        .headers_mut()
        .insert(DEADLINE, soon.parse().unwrap());
    let late = code(&slow.server(), "k05", message).await;
    assert_eq!(late, "k09.unavailable.deadline");
    slow.finish().await;
}

#[tokio::test]
async fn work_goes_on_when_the_caller_leaves() {
    let slow = Arc::new(Slow::default());
    let server = slow.server();
    let answer = server.answer(Some("k05"), get("/v1/notes/1"));
    let left = timeout(Duration::from_millis(200), answer).await;
    assert!(left.is_err());
    slow.finish().await;
}

/// Fails with an error of another component.
fn foreign(_: Arc<()>, _: Request) -> Ready<Outcome> {
    ready(Err(catalogue("k18").problem("halted.keys")))
}

fn panics(_: Arc<()>, _: Request) -> Ready<Outcome> {
    panic!("as the test wants it")
}

#[tokio::test]
async fn a_handler_that_fails_gives_an_error_of_its_component() {
    let provided = Provided::new(CONTRACT).unwrap();
    let provided = provided.handle("readNote", &Arc::new(()), foreign);
    let server = server(Parts {
        provided: vec![provided.handle("readOpen", &Arc::new(()), panics)],
        ..parts(&Arc::default())
    });
    for path in ["/v1/notes/1", "/v1/open"] {
        let found = code(&server, "k05", get(path)).await;
        assert_eq!(found, "k09.internal.unexpected", "{path}");
    }
}

#[tokio::test]
async fn the_end_does_not_wait_for_a_connection_without_a_request() {
    let installation = Installation::new().unwrap();
    let identity = installation.identity("k09").await.unwrap();
    let acceptors = Acceptors::of(&identity).unwrap();
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = listener.local_addr().unwrap();
    let stop = CancellationToken::new();
    let server = server(parts(&Arc::default()));
    let running = tokio::spawn(listen(listener, acceptors, server, stop.clone()));
    let _silent = TcpStream::connect(address).await.unwrap();
    let secured = TcpStream::connect(address).await.unwrap();
    let caller = installation.identity("k05").await.unwrap();
    let connector = caller.connector("k09").unwrap();
    let _secured = connector.secure("127.0.0.1", secured).await.unwrap();
    stop.cancel();
    let ended = timeout(Duration::from_secs(5), running).await;
    ended.unwrap().unwrap().unwrap();
}
