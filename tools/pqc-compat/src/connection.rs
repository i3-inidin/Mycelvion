//! One connection between two programs: the client sends a line, the server sends it back.

use std::io::{BufRead, BufReader, Read, Write};
use std::net::{SocketAddr, TcpListener, TcpStream};
use std::sync::Arc;
use std::time::Duration;

use rustls::crypto::SupportedKxGroup;
use rustls::pki_types::{CertificateDer, ServerName};
use rustls::{
    ClientConfig, ClientConnection, CommonState, NamedGroup, ProtocolVersion, ServerConfig,
    ServerConnection, StreamOwned,
};

use crate::certificates::SERVER;
use crate::settings::Failure;

/// Ends a connection that hangs, so that a test fails instead of waiting.
const LIMIT: Duration = Duration::from_secs(20);

/// The line every client of this crate sends.
const GREETING: &str = "greetings from rust\n";

/// What a connection used, as one side saw it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Report {
    /// The TLS version.
    pub version: Option<ProtocolVersion>,
    /// The key exchange group.
    pub group: Option<NamedGroup>,
    /// The certificates the other side presented.
    pub peer: Vec<CertificateDer<'static>>,
}

/// Accepts one connection, sends the first line back and reports.
///
/// # Errors
///
/// Returns an error when the handshake or the exchange fails.
pub fn serve(listener: &TcpListener, config: Arc<ServerConfig>) -> Result<Report, Failure> {
    let (socket, _) = listener.accept()?;
    limit(&socket)?;
    let mut stream = StreamOwned::new(ServerConnection::new(config)?, socket);
    let line = read_line(&mut stream)?;
    stream.write_all(line.as_bytes())?;
    stream.conn.send_close_notify();
    stream.flush()?;
    Ok(describe(&stream.conn))
}

/// Opens one connection, expects its line back and reports.
///
/// # Errors
///
/// Returns an error when the handshake or the exchange fails.
pub fn dial(address: SocketAddr, config: Arc<ClientConfig>) -> Result<Report, Failure> {
    let socket = TcpStream::connect_timeout(&address, LIMIT)?;
    limit(&socket)?;
    let connection = ClientConnection::new(config, ServerName::try_from(SERVER)?)?;
    let mut stream = StreamOwned::new(connection, socket);
    stream.write_all(GREETING.as_bytes())?;
    stream.flush()?;
    if read_line(&mut stream)? != GREETING {
        return Err("another line came back".into());
    }
    Ok(describe(&stream.conn))
}

/// Limits how long one read or write may take.
fn limit(socket: &TcpStream) -> Result<(), Failure> {
    socket.set_read_timeout(Some(LIMIT))?;
    socket.set_write_timeout(Some(LIMIT))?;
    Ok(())
}

/// Reads one line. The buffer is dropped with what follows, which is nothing in these tests.
fn read_line(stream: impl Read) -> Result<String, Failure> {
    let mut line = String::new();
    BufReader::new(stream).read_line(&mut line)?;
    if line.ends_with('\n') {
        Ok(line)
    } else {
        Err("connection ended early".into())
    }
}

/// Reports what a connection negotiated.
fn describe(connection: &CommonState) -> Report {
    Report {
        version: connection.protocol_version(),
        group: connection
            .negotiated_key_exchange_group()
            .map(SupportedKxGroup::name),
        peer: connection.peer_certificates().unwrap_or_default().to_vec(),
    }
}
