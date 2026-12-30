//! The client side of connections between components, and the HTTP client on top of it.

use std::io;
use std::pin::Pin;
use std::sync::Arc;
use std::task::{Context, Poll};
use std::time::Duration;

use bytes::Bytes;
use http::Uri;
use http_body_util::Full;
use hyper::rt::{Read, ReadBufCursor, Write};
use hyper_util::client::legacy::Client;
use hyper_util::client::legacy::connect::{Connected, Connection};
use hyper_util::rt::{TokioExecutor, TokioIo, TokioTimer};
use rustls::pki_types::ServerName;
use tokio::io::{AsyncRead, AsyncWrite};
use tokio::net::TcpStream;
use tokio::time::timeout;
use tokio_rustls::TlsConnector;
use tokio_rustls::client::TlsStream;
use tower_service::Service;

use crate::anchors::{Anchors, Usage};
use crate::refusal::{describe, excerpt};
use crate::tls::{self, Demand, HANDSHAKE, Shown};
use crate::{Pending, Refusal, Trust};

/// The limits of HTTP connections (interface catalogue 3).
const IDLE: Duration = Duration::from_secs(90);
const IDLE_CONNECTIONS: usize = 16;
const MAX_HEADERS: u32 = 64 << 10;

/// Calls one component over HTTP. Its connections come from a [`Connector`].
pub type Transport = Client<Connector, Full<Bytes>>;

/// How far a connector checks its server.
pub(crate) enum Proof {
    /// Not at all. Only for the first trust bundle, which is verified by its own signature.
    Nothing,
    /// Chain and name, but not the revocation. Only for the calls that load revocation lists.
    Name(Arc<Anchors>),
    /// Everything.
    Full(Arc<Trust>),
}

/// Opens connections to one component.
#[derive(Clone)]
pub struct Connector {
    tls: TlsConnector,
    trust: Option<Arc<Trust>>,
}

impl Connector {
    pub(crate) fn new(
        component: &str,
        proof: Proof,
        shown: Option<Arc<Shown>>,
        speaks_http: bool,
    ) -> Result<Self, Refusal> {
        let wanted = component.to_owned();
        let (demand, trust) = match proof {
            Proof::Nothing => (Demand::Nothing, None),
            Proof::Name(anchors) => (Demand::Component(anchors, wanted), None),
            Proof::Full(trust) => {
                let anchors = Arc::clone(trust.anchors());
                (Demand::Component(anchors, wanted), Some(trust))
            }
        };
        let settings = tls::client(demand, shown, speaks_http)?;
        Ok(Self {
            tls: settings.into(),
            trust,
        })
    }

    /// Secures an open stream to a host. The host only selects the server name in the handshake;
    /// the peer is known by the component name in its certificate.
    ///
    /// # Errors
    ///
    /// Returns why the peer must not be used, or that the handshake failed.
    pub async fn secure<S>(&self, host: &str, stream: S) -> Result<TlsStream<S>, Refusal>
    where
        S: AsyncRead + AsyncWrite + Unpin,
    {
        let host = host.trim_start_matches('[').trim_end_matches(']');
        let name = ServerName::try_from(host.to_owned())
            .map_err(|_| Refusal::Unreachable(format!("host name {}", excerpt(host))))?;
        timeout(HANDSHAKE, self.shake_hands(name, stream))
            .await
            .map_err(|_| Refusal::Unreachable("the handshake took too long".to_owned()))?
    }

    async fn shake_hands<S>(
        &self,
        name: ServerName<'static>,
        stream: S,
    ) -> Result<TlsStream<S>, Refusal>
    where
        S: AsyncRead + AsyncWrite + Unpin,
    {
        let connected = self.tls.connect(name, stream).await;
        let stream = connected.map_err(|error| tls::failure(&error))?;
        if let Some(trust) = &self.trust {
            let presented = stream.get_ref().1.peer_certificates().unwrap_or_default();
            trust.check(presented, Usage::Server).await?;
        }
        Ok(stream)
    }

    /// Opens a connection to the host and port of an address.
    async fn open(self, address: Uri) -> Result<Channel, Refusal> {
        let Some(host) = address.host() else {
            return Err(Refusal::Unreachable("address without a host".to_owned()));
        };
        let port = address.port_u16().unwrap_or(443);
        let stream = timeout(HANDSHAKE, TcpStream::connect((host, port)))
            .await
            .map_err(|_| Refusal::Unreachable("no connection in time".to_owned()))?
            .and_then(|stream| stream.set_nodelay(true).map(|()| stream))
            .map_err(|error| Refusal::Unreachable(describe(&error)))?;
        let secured = self.secure(host, stream).await?;
        Ok(Channel(TokioIo::new(secured)))
    }
}

impl Service<Uri> for Connector {
    type Response = Channel;
    type Error = Refusal;
    type Future = Pending<'static, Channel>;

    fn poll_ready(&mut self, _: &mut Context<'_>) -> Poll<Result<(), Refusal>> {
        Poll::Ready(Ok(()))
    }

    fn call(&mut self, address: Uri) -> Self::Future {
        Box::pin(self.clone().open(address))
    }
}

/// Returns the HTTP client over a connector.
pub(crate) fn transport(connector: Connector) -> Transport {
    Client::builder(TokioExecutor::new())
        .pool_timer(TokioTimer::new())
        .pool_idle_timeout(IDLE)
        .pool_max_idle_per_host(IDLE_CONNECTIONS)
        .http1_max_buf_size(MAX_HEADERS as usize)
        .http2_max_header_list_size(MAX_HEADERS)
        .build(connector)
}

/// A checked connection as the HTTP client uses it.
pub struct Channel(TokioIo<TlsStream<TcpStream>>);

impl Connection for Channel {
    fn connected(&self) -> Connected {
        let (_, session) = self.0.inner().get_ref();
        if session.alpn_protocol() == Some(b"h2") {
            Connected::new().negotiated_h2()
        } else {
            Connected::new()
        }
    }
}

impl Read for Channel {
    fn poll_read(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
        buffer: ReadBufCursor<'_>,
    ) -> Poll<io::Result<()>> {
        Read::poll_read(Pin::new(&mut self.0), context, buffer)
    }
}

impl Write for Channel {
    fn poll_write(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
        data: &[u8],
    ) -> Poll<io::Result<usize>> {
        Write::poll_write(Pin::new(&mut self.0), context, data)
    }

    fn poll_flush(mut self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        Write::poll_flush(Pin::new(&mut self.0), context)
    }

    fn poll_shutdown(mut self: Pin<&mut Self>, context: &mut Context<'_>) -> Poll<io::Result<()>> {
        Write::poll_shutdown(Pin::new(&mut self.0), context)
    }

    fn is_write_vectored(&self) -> bool {
        Write::is_write_vectored(&self.0)
    }

    fn poll_write_vectored(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
        data: &[io::IoSlice<'_>],
    ) -> Poll<io::Result<usize>> {
        Write::poll_write_vectored(Pin::new(&mut self.0), context, data)
    }
}
