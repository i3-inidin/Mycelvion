//! TLS between components over real connections, and every peer that must be refused.

use std::net::SocketAddr;
use std::sync::Arc;

use rustls::crypto::{CryptoProvider, aws_lc_rs};
use rustls::version::TLS13;
use rustls::{ClientConfig, NamedGroup};
use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::mpsc::{UnboundedReceiver, unbounded_channel};
use tokio_rustls::TlsConnector;

use super::Identity;
use crate::anchors::Usage;
use crate::connector::{Connector, Proof};
use crate::local_ca::LocalAuthority;
use crate::tls::{Demand, provider};
use crate::{Acceptor, Name, Refusal};

fn authority() -> Arc<LocalAuthority> {
    LocalAuthority::new("test", "https://k22.test").unwrap()
}

/// A server that sends every accepted peer the name it saw, and tells the test the same.
struct Server {
    address: SocketAddr,
    outcomes: UnboundedReceiver<Result<Option<Name>, Refusal>>,
}

impl Server {
    async fn start(own: &Identity, is_certificate_required: bool) -> Self {
        let acceptor = own.acceptor(is_certificate_required).unwrap();
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let address = listener.local_addr().unwrap();
        let (report, outcomes) = unbounded_channel();
        tokio::spawn(async move {
            while let Ok((stream, _)) = listener.accept().await {
                // A test that has seen enough no longer listens.
                let _ = report.send(greet(&acceptor, stream).await);
            }
        });
        Self { address, outcomes }
    }

    /// Connects and returns what the server sent and what it saw.
    async fn meet(&mut self, connector: &Connector) -> (Result<String, Refusal>, Seen) {
        let stream = TcpStream::connect(self.address).await.unwrap();
        let received = match connector.secure("127.0.0.1", stream).await {
            Ok(mut stream) => {
                let (_, session) = stream.get_ref();
                let group = session.negotiated_key_exchange_group().unwrap();
                assert_eq!(group.name(), NamedGroup::X25519MLKEM768);
                let mut text = String::new();
                let outcome = stream.read_to_string(&mut text).await;
                outcome
                    .map(|_| text)
                    .map_err(|error| Refusal::Unreachable(error.to_string()))
            }
            Err(refusal) => Err(refusal),
        };
        (received, self.outcomes.recv().await.unwrap())
    }
}

type Seen = Result<Option<Name>, Refusal>;

/// Accepts a connection and sends the peer the name the server has for it.
async fn greet(acceptor: &Acceptor, stream: TcpStream) -> Seen {
    let (mut stream, peer) = acceptor.accept(stream).await?;
    let seen = peer.as_ref().map_or("nobody", Name::component);
    stream.write_all(seen.as_bytes()).await.unwrap();
    stream.shutdown().await.unwrap();
    Ok(peer)
}

#[tokio::test]
async fn components_prove_their_names() {
    let authority = authority();
    let own = authority.identity("k13").await.unwrap();
    let client = authority.identity("k09-connector-graph").await.unwrap();
    let mut server = Server::start(&own, true).await;

    let (received, seen) = server.meet(&client.connector("k13").unwrap()).await;
    assert_eq!(received.unwrap(), "k09-connector-graph");
    let peer = seen.unwrap().unwrap();
    assert_eq!(peer, *client.name());
    assert_eq!(peer.number(), "k09");

    let (received, _) = server.meet(&client.connector("k02").unwrap()).await;
    let expected = Refusal::WrongPeer {
        wanted: "k02".to_owned(),
        got: "k13".to_owned(),
    };
    assert_eq!(received, Err(expected));
}

#[tokio::test]
async fn only_post_quantum_peers_connect() {
    let authority = authority();
    let own = authority.identity("k13").await.unwrap();
    let mut server = Server::start(&own, false).await;
    let classical = CryptoProvider {
        kx_groups: vec![aws_lc_rs::kx_group::X25519, aws_lc_rs::kx_group::SECP256R1],
        ..provider().as_ref().clone()
    };
    let settings = ClientConfig::builder_with_provider(Arc::new(classical))
        .with_protocol_versions(&[&TLS13])
        .unwrap()
        .dangerous()
        .with_custom_certificate_verifier(Arc::new(Demand::Nothing))
        .with_no_client_auth();
    let connector = TlsConnector::from(Arc::new(settings));
    let stream = TcpStream::connect(server.address).await.unwrap();
    let name = "k13.test".try_into().unwrap();
    assert!(connector.connect(name, stream).await.is_err());
    let seen = server.outcomes.recv().await.unwrap();
    assert!(matches!(seen, Err(Refusal::Unreachable(_))), "{seen:?}");
}

#[tokio::test]
async fn peers_without_a_certificate_of_the_installation_are_refused() {
    let (authority, other) = (authority(), authority());
    let own = authority.identity("k13").await.unwrap();
    let (mut strict, mut open) = (
        Server::start(&own, true).await,
        Server::start(&own, false).await,
    );
    let component = authority.identity("k02").await.unwrap();
    let stranger = other.identity("k02").await.unwrap();
    let trusting = || Proof::Full(Arc::clone(component.trust()));

    let anonymous = Connector::new("k13", trusting(), None, false).unwrap();
    let (received, seen) = strict.meet(&anonymous).await;
    assert!(
        received.is_err() && seen.is_err(),
        "a certificate is required"
    );
    let (received, seen) = open.meet(&anonymous).await;
    assert_eq!(received.unwrap(), "nobody");
    assert_eq!(seen, Ok(None));

    let (received, _) = open.meet(&stranger.connector("k13").unwrap()).await;
    assert!(
        matches!(received, Err(Refusal::Untrusted(_))),
        "{received:?}"
    );

    let shown = Some(Arc::clone(&stranger.shown));
    let mixed = Connector::new("k13", trusting(), shown, false).unwrap();
    let (received, seen) = open.meet(&mixed).await;
    assert!(received.is_err());
    assert!(matches!(seen, Err(Refusal::Untrusted(_))), "{seen:?}");
}

#[tokio::test]
async fn a_revoked_peer_is_refused_until_it_has_a_new_certificate() {
    let authority = authority();
    let own = authority.identity("k13").await.unwrap();
    let client = authority.identity("k09").await.unwrap();
    let mut server = Server::start(&own, true).await;
    let connector = client.connector("k13").unwrap();
    assert!(server.meet(&connector).await.1.is_ok());

    let first = client.serial();
    authority.revoke(&client);
    own.trust().refresh_lists().await.unwrap();
    let (received, seen) = server.meet(&connector).await;
    assert!(received.is_err(), "the server closes the connection");
    assert_eq!(seen, Err(Refusal::Revoked));

    client.renew().await.unwrap();
    assert_ne!(client.serial(), first);
    assert!(server.meet(&connector).await.1.is_ok());
}

#[tokio::test]
async fn a_withdrawn_authority_ends_all_trust() {
    let authority = authority();
    let component = authority.identity("k13").await.unwrap();
    let trust = component.trust();
    let presented = component.presented();
    assert!(trust.check(&presented, Usage::Server).await.is_ok());
    authority.withdraw_root();
    trust.refresh_bundle().await.unwrap();
    let outcome = trust.check(&presented, Usage::Server).await;
    assert_eq!(outcome, Err(Refusal::Revoked));
}

#[tokio::test]
async fn a_certificate_for_another_name_is_not_used() {
    let authority = authority();
    let component = authority.identity("k09").await.unwrap();
    let name = Name::new("test", "k18").unwrap();
    let trust = Arc::clone(component.trust());
    let issuer = Arc::clone(&component.issuer);
    let outcome = Identity::create(name, trust, issuer).await;
    assert!(matches!(outcome, Err(Refusal::Authority(_))));
}
