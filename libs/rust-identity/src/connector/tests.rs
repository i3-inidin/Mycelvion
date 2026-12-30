//! Calls to a component with an instance that is gone without a word.

use std::future::pending;
use std::net::SocketAddr;
use std::time::Duration;

use tokio::net::{TcpListener, TcpSocket, TcpStream};
use tokio::time::timeout;

use crate::Acceptor;
use crate::local_ca::LocalAuthority;
use crate::refusal::describe;

/// Opens a port on this machine.
async fn listen() -> (TcpListener, SocketAddr) {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let address = listener.local_addr().unwrap();
    (listener, address)
}

/// Accepts one connection as a component and then says nothing more.
async fn fall_silent(listener: TcpListener, acceptor: Acceptor) {
    let (stream, _) = listener.accept().await.unwrap();
    let _open = acceptor.accept(stream).await;
    pending::<()>().await;
}

/// Fills a port that leaves every further attempt to connect without an answer, as if its machine
/// were gone. Linux does so when a listener has no place for one more connection.
async fn fill(full: SocketAddr) -> Vec<TcpStream> {
    let mut open = Vec::new();
    while let Ok(stream) = timeout(Duration::from_millis(200), TcpStream::connect(full)).await {
        open.push(stream.unwrap());
    }
    open
}

#[tokio::test]
async fn a_silent_connection_is_given_up() {
    let authority = LocalAuthority::new("test", "https://k22.test").unwrap();
    let own = authority.identity("k14").await.unwrap();
    let (listener, address) = listen().await;
    tokio::spawn(fall_silent(listener, own.acceptor(true).unwrap()));
    let caller = authority.identity("k09").await.unwrap();
    let transport = caller.transport("k14").unwrap();
    let call = transport.get(format!("https://{address}/").parse().unwrap());
    let ended = timeout(Duration::from_secs(15), call).await;
    let reason = describe(&ended.unwrap().unwrap_err());
    assert!(reason.contains("keep-alive timed out"), "{reason}");
}

/// Of four addresses the last one is right: the machine of the first is gone, the process of the
/// second hangs, and at the third another component answers.
#[tokio::test]
async fn the_address_at_which_the_component_proves_its_name_is_used() {
    let authority = LocalAuthority::new("test", "https://k22.test").unwrap();
    let full = TcpSocket::new_v4().unwrap();
    full.bind("127.0.0.1:0".parse().unwrap()).unwrap();
    let full = full.listen(0).unwrap();
    let gone = full.local_addr().unwrap();
    let _open = fill(gone).await;
    let (_nobody_accepts, hanging) = listen().await;
    let mut places = vec![gone, hanging];
    for component in ["k13", "k14"] {
        let own = authority.identity(component).await.unwrap();
        let (listener, address) = listen().await;
        tokio::spawn(fall_silent(listener, own.acceptor(true).unwrap()));
        places.push(address);
    }
    let caller = authority.identity("k09").await.unwrap();
    let connector = caller.connector("k14").unwrap();
    let stream = connector.reach("k14.test", &places).await.unwrap();
    assert_eq!(stream.get_ref().0.peer_addr().unwrap(), places[3]);
    let nobody = connector.reach("k14.test", &[]).await;
    assert!(nobody.is_err(), "a host without an address is reached");
}
