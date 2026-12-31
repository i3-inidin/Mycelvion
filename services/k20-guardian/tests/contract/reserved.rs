//! An address for a unit that has not started yet.

use std::io;
use std::net::Ipv4Addr;

use tokio::net::TcpSocket;

/// An address that the system gives to nobody else as long as this is there: neither to another
/// test nor to a connection that begins on this machine. Its socket does not listen. Linux therefore
/// lets the unit listen at the same address, because the listeners of tokio have `SO_REUSEADDR`, too.
pub struct Reserved {
    /// Host and port.
    pub address: String,
    _socket: TcpSocket,
}

impl Reserved {
    /// Lets the system choose an address on the loopback interface.
    pub fn new() -> io::Result<Self> {
        let socket = TcpSocket::new_v4()?;
        socket.set_reuseaddr(true)?;
        socket.bind((Ipv4Addr::LOCALHOST, 0).into())?;
        Ok(Self {
            address: socket.local_addr()?.to_string(),
            _socket: socket,
        })
    }
}
