//! Connects the database client with the TLS of the installation.

use std::io;
use std::pin::Pin;
use std::task::{Context, Poll};

use mycelvion_callctx::Pending;
use mycelvion_identity::{Connector, Refusal};
use tokio::io::{AsyncRead, AsyncWrite, ReadBuf};
use tokio::net::TcpStream;
use tokio_postgres::tls::{ChannelBinding, TlsConnect, TlsStream};

/// Secures a connection to the database, whose certificate must carry the name of the connector.
pub(super) struct Secure {
    pub(super) connector: Connector,
    pub(super) host: String,
}

impl TlsConnect<TcpStream> for Secure {
    type Stream = Secured;
    type Error = Refusal;
    type Future = Pending<'static, Result<Secured, Refusal>>;

    fn connect(self, stream: TcpStream) -> Self::Future {
        Box::pin(async move {
            let secured = self.connector.secure(&self.host, stream).await?;
            Ok(Secured(Box::pin(secured)))
        })
    }
}

/// What the client reads from and writes to.
trait Duplex: AsyncRead + AsyncWrite + Send {}

impl<S: AsyncRead + AsyncWrite + Send> Duplex for S {}

/// A connection whose other side is known.
pub(super) struct Secured(Pin<Box<dyn Duplex>>);

impl TlsStream for Secured {
    /// The binding of the password to the connection would need the hash function of the
    /// certificate's signature, which ML-DSA does not have (RFC 5929). Both sides are known by
    /// their certificates already.
    fn channel_binding(&self) -> ChannelBinding {
        ChannelBinding::none()
    }
}

impl AsyncRead for Secured {
    fn poll_read(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
        buffer: &mut ReadBuf<'_>,
    ) -> Poll<io::Result<()>> {
        self.0.as_mut().poll_read(context, buffer)
    }
}

impl AsyncWrite for Secured {
    fn poll_write(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
        data: &[u8],
    ) -> Poll<io::Result<usize>> {
        self.0.as_mut().poll_write(context, data)
    }

    fn poll_flush(mut self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        self.0.as_mut().poll_flush(context)
    }

    fn poll_shutdown(mut self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        self.0.as_mut().poll_shutdown(context)
    }
}
