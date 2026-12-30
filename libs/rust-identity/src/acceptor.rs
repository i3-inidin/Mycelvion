//! The server side of connections between components.

use std::sync::Arc;

use tokio::io::{AsyncRead, AsyncWrite};
use tokio::time::timeout;
use tokio_rustls::TlsAcceptor;
use tokio_rustls::server::TlsStream;

use crate::anchors::Usage;
use crate::tls::{self, HANDSHAKE, Shown};
use crate::{Name, Refusal, Trust};

/// Accepts connections of components, and of others when the server allows them.
#[derive(Clone)]
pub struct Acceptor {
    tls: TlsAcceptor,
    trust: Arc<Trust>,
}

impl Acceptor {
    pub(crate) fn new(
        shown: Arc<Shown>,
        trust: Arc<Trust>,
        is_mandatory: bool,
    ) -> Result<Self, Refusal> {
        let settings = tls::server(shown, Arc::clone(trust.anchors()), is_mandatory)?;
        Ok(Self {
            tls: settings.into(),
            trust,
        })
    }

    /// Secures an accepted connection and returns the component behind it, or `None` when the peer
    /// sent no certificate and the server allows that.
    ///
    /// # Errors
    ///
    /// Returns why the peer must not be accepted; the connection is closed then.
    pub async fn accept<S>(&self, stream: S) -> Result<(TlsStream<S>, Option<Name>), Refusal>
    where
        S: AsyncRead + AsyncWrite + Unpin,
    {
        timeout(HANDSHAKE, self.shake_hands(stream))
            .await
            .map_err(|_| Refusal::Unreachable("the handshake took too long".to_owned()))?
    }

    async fn shake_hands<S>(&self, stream: S) -> Result<(TlsStream<S>, Option<Name>), Refusal>
    where
        S: AsyncRead + AsyncWrite + Unpin,
    {
        let accepted = self.tls.accept(stream).await;
        let stream = accepted.map_err(|error| tls::failure(&error))?;
        let peer = match stream.get_ref().1.peer_certificates() {
            Some(presented) => Some(self.trust.check(presented, Usage::Client).await?),
            None => None,
        };
        Ok((stream, peer))
    }
}
