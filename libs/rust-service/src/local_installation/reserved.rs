//! An address for a unit that a test is about to start.

use std::io;
use std::net::Ipv4Addr;

use tokio::net::TcpSocket;

/// An address that the system gives to nobody else as long as this is there: neither to another
/// test nor to a connection that begins on this machine. Its socket does not listen. On Linux the
/// unit can therefore listen at the same address, because the listeners of tokio have
/// `SO_REUSEADDR`, too.
pub struct Reserved {
    /// Host and port.
    pub address: String,
    _socket: TcpSocket,
}

impl Reserved {
    /// Lets the system choose an address on the loopback interface.
    ///
    /// # Errors
    ///
    /// Returns why the system has none.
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
