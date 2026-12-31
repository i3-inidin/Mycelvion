//! An address that waits for a unit.

use std::io::ErrorKind;

use mycelvion_service::local_installation::Reserved;
use tokio::net::{TcpListener, TcpSocket, TcpStream};

#[tokio::test]
async fn a_reserved_address_is_there_for_the_unit_and_for_nobody_else() {
    let reserved = Reserved::new().unwrap();
    let address = &reserved.address;
    let nobody = TcpStream::connect(address).await.unwrap_err();
    assert_eq!(nobody.kind(), ErrorKind::ConnectionRefused);

    // Whoever does not know that the address waits for a listener does not get it.
    let other = TcpSocket::new_v4().unwrap();
    let taken = other.bind(address.parse().unwrap()).unwrap_err();
    assert_eq!(taken.kind(), ErrorKind::AddrInUse);

    let _unit = TcpListener::bind(address).await.unwrap();
    TcpStream::connect(address).await.unwrap();
    let second = TcpListener::bind(address).await.unwrap_err();
    assert_eq!(second.kind(), ErrorKind::AddrInUse);
}
