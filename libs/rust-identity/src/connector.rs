//! The client side of connections between components, and the HTTP client on top of it.

mod tried;

use std::io;
use std::net::SocketAddr;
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
use tokio::net::{TcpStream, lookup_host};
use tokio::time::timeout;
use tokio_rustls::TlsConnector;
use tokio_rustls::client::TlsStream;
use tower_service::Service;

use crate::anchors::{Anchors, Usage};
use crate::refusal::{describe, excerpt};
use crate::tls::{self, Demand, HANDSHAKE, Shown};
use crate::{Pending, Refusal, Trust};

use tried::Tried;

/// The limits of HTTP connections (interface catalogue 3).
const IDLE: Duration = Duration::from_secs(90);
const IDLE_CONNECTIONS: usize = 16;
const MAX_HEADERS: u32 = 64 << 10;

/// How long nothing may come on a connection before its other end is asked whether it is still
/// there, and also how long that end has to answer.
const QUIET: Duration = Duration::from_secs(5);

/// Calls one component over HTTP. Its connections come from a [`Connector`].
pub type Transport = Client<Connector, Full<Bytes>>;

/// A checked connection.
type Secured = TlsStream<TcpStream>;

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
    tried: Arc<Tried>,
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
            tried: Arc::default(),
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
        let places = timeout(HANDSHAKE, lookup_host((host, port)))
            .await
            .map_err(|_| Refusal::Unreachable("no address in time".to_owned()))?
            .map_err(|error| Refusal::Unreachable(describe(&error)))?
            .collect();
        let secured = self.reach(host, places).await?;
        Ok(Channel(TokioIo::new(secured)))
    }

    /// Connects to the first address of a host at which the component proves its name. All share
    /// the time: an instance whose machine is gone or whose process hangs gives no answer in its
    /// share, and so it does not hide the others. When the caller gives up sooner, the next attempt
    /// begins with another address.
    async fn reach(&self, host: &str, mut places: Vec<SocketAddr>) -> Result<Secured, Refusal> {
        let number = u32::try_from(places.len()).unwrap_or(u32::MAX);
        let mut refusal = Refusal::Unreachable("host without an address".to_owned());
        self.tried.sort(&mut places);
        for place in places {
            self.tried.begin(place);
            match timeout(HANDSHAKE / number, self.connect(host, place)).await {
                Ok(Ok(stream)) => {
                    self.tried.forget(place);
                    return Ok(stream);
                }
                Ok(Err(reason)) => refusal = reason,
                Err(_) => refusal = Refusal::Unreachable(format!("{place} did not answer in time")),
            }
        }
        Err(refusal)
    }

    /// Connects to one address of a host.
    async fn connect(&self, host: &str, place: SocketAddr) -> Result<Secured, Refusal> {
        let stream = TcpStream::connect(place)
            .await
            .and_then(|stream| stream.set_nodelay(true).map(|()| stream))
            .map_err(|error| Refusal::Unreachable(format!("{place}: {}", describe(&error))))?;
        self.secure(host, stream).await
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

/// Returns the HTTP client over a connector. It gives up a connection whose other end is gone
/// without a word, as after a loss of power; otherwise all calls would go on waiting for that end,
/// although another instance of the component could answer them.
pub(crate) fn transport(connector: Connector) -> Transport {
    Client::builder(TokioExecutor::new())
        .timer(TokioTimer::new())
        .pool_timer(TokioTimer::new())
        .pool_idle_timeout(IDLE)
        .pool_max_idle_per_host(IDLE_CONNECTIONS)
        .http1_max_buf_size(MAX_HEADERS as usize)
        .http2_max_header_list_size(MAX_HEADERS)
        .http2_keep_alive_interval(QUIET)
        .http2_keep_alive_timeout(QUIET)
        .http2_keep_alive_while_idle(true)
        .build(connector)
}

/// A checked connection as the HTTP client uses it.
pub struct Channel(TokioIo<Secured>);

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

#[cfg(test)]
#[cfg(feature = "local-ca")]
mod tests;
