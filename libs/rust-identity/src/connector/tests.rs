//! Calls to a component with an instance that is gone without a word.

use std::future::pending;
use std::time::Duration;

use tokio::net::{TcpListener, TcpSocket, TcpStream};
use tokio::time::timeout;

use super::connect;
use crate::local_ca::LocalAuthority;
use crate::refusal::describe;
use crate::tls::HANDSHAKE;

#[tokio::test]
async fn a_silent_connection_is_given_up() {
    let authority = LocalAuthority::new("test", "https://k22.test").unwrap();
    let acceptor = authority.identity("k14").await.unwrap().acceptor(true);
    let acceptor = acceptor.unwrap();
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = format!("https://{}/", listener.local_addr().unwrap());
    tokio::spawn(async move {
        let (stream, _) = listener.accept().await.unwrap();
        let _silent = acceptor.accept(stream).await.unwrap();
        pending::<()>().await;
    });
    let caller = authority.identity("k09").await.unwrap();
    let transport = caller.transport("k14").unwrap();
    let call = transport.get(address.parse().unwrap());
    let ended = timeout(Duration::from_secs(15), call).await;
    let reason = describe(&ended.unwrap().unwrap_err());
    assert!(reason.contains("keep-alive timed out"), "{reason}");
}

#[tokio::test]
async fn a_silent_address_does_not_hide_the_next() {
    // Linux does not answer who connects to a listener without a place for one more connection.
    let full = TcpSocket::new_v4().unwrap();
    full.bind("127.0.0.1:0".parse().unwrap()).unwrap();
    let full = full.listen(0).unwrap();
    let silent = full.local_addr().unwrap();
    let mut open = Vec::new();
    while let Ok(stream) = timeout(Duration::from_millis(200), TcpStream::connect(silent)).await {
        open.push(stream.unwrap());
    }
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let places = [silent, listener.local_addr().unwrap()];
    let stream = timeout(HANDSHAKE, connect(&places)).await;
    let reached = stream.unwrap().unwrap().peer_addr().unwrap();
    assert_eq!(reached, places[1]);
}
