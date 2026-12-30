//! TLS between components: 1.3, `X25519MLKEM768`, ML-DSA-65 certificates, nothing else
//! (guideline 7.4).
//!
//! A handshake checks everything about a peer that needs no call: chain, algorithms, use and name.
//! The acceptor and the connector check the revocation right after it, before they hand out the
//! connection, because the list may have to be loaded first. Sessions are never resumed; a resumed
//! one would skip these checks.

use std::error::Error as _;
use std::fmt;
use std::io;
use std::sync::{Arc, PoisonError, RwLock};
use std::time::Duration;

use rustls::client::danger::{HandshakeSignatureValid, ServerCertVerified, ServerCertVerifier};
use rustls::client::{ResolvesClientCert, Resumption};
use rustls::crypto::{
    CryptoProvider, WebPkiSupportedAlgorithms, aws_lc_rs, verify_tls13_signature,
};
use rustls::pki_types::{CertificateDer, ServerName, SignatureVerificationAlgorithm, UnixTime};
use rustls::server::danger::{ClientCertVerified, ClientCertVerifier};
use rustls::server::{ClientHello, NoServerSessionStorage, ResolvesServerCert};
use rustls::sign::CertifiedKey;
use rustls::version::TLS13;
use rustls::{
    CertificateError, ClientConfig, DigitallySignedStruct, DistinguishedName, Error, OtherError,
    PeerIncompatible, ServerConfig, SignatureScheme,
};

use crate::Refusal;
use crate::anchors::{Anchors, Moment, Usage};
use crate::refusal::describe;

/// How long opening a connection may take, with the check of the peer.
pub(crate) const HANDSHAKE: Duration = Duration::from_secs(10);

/// The protocols of HTTP connections, the preferred one first.
const HTTP: [&[u8]; 2] = [b"h2", b"http/1.1"];

/// The one signature algorithm of component certificates.
static ML_DSA_65: &[&dyn SignatureVerificationAlgorithm] = &[webpki::aws_lc_rs::ML_DSA_65];

/// The same algorithm by its name in TLS.
static SCHEMES: &[(SignatureScheme, &[&dyn SignatureVerificationAlgorithm])] =
    &[(SignatureScheme::ML_DSA_65, ML_DSA_65)];

/// The signatures a component accepts.
static ALGORITHMS: WebPkiSupportedAlgorithms = WebPkiSupportedAlgorithms {
    all: ML_DSA_65,
    mapping: SCHEMES,
};

/// The cryptography of a component. The key exchange has one entry on purpose: a peer that offers
/// only a classical group cannot connect.
pub(crate) fn provider() -> Arc<CryptoProvider> {
    Arc::new(CryptoProvider {
        kx_groups: vec![aws_lc_rs::kx_group::X25519MLKEM768],
        signature_verification_algorithms: ALGORITHMS,
        ..aws_lc_rs::default_provider()
    })
}

/// The certificate of this component that every new connection shows.
#[derive(Default)]
pub(crate) struct Shown(RwLock<Option<Arc<CertifiedKey>>>);

impl fmt::Debug for Shown {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str("Shown")
    }
}

impl Shown {
    pub(crate) fn replace(&self, certificate: Arc<CertifiedKey>) {
        *self.0.write().unwrap_or_else(PoisonError::into_inner) = Some(certificate);
    }

    fn current(&self) -> Option<Arc<CertifiedKey>> {
        self.0
            .read()
            .unwrap_or_else(PoisonError::into_inner)
            .clone()
    }
}

impl ResolvesServerCert for Shown {
    fn resolve(&self, _: ClientHello<'_>) -> Option<Arc<CertifiedKey>> {
        self.current()
    }
}

impl ResolvesClientCert for Shown {
    fn resolve(&self, _: &[&[u8]], _: &[SignatureScheme]) -> Option<Arc<CertifiedKey>> {
        self.current()
    }

    fn has_certs(&self) -> bool {
        self.current().is_some()
    }
}

/// What a client demands of the server it calls.
#[derive(Debug)]
pub(crate) enum Demand {
    /// Nothing. Only for the first trust bundle, which is verified by its own signature.
    Nothing,
    /// A certificate of the installation for one component.
    Component(Arc<Anchors>, String),
}

impl ServerCertVerifier for Demand {
    fn verify_server_cert(
        &self,
        end_entity: &CertificateDer<'_>,
        intermediates: &[CertificateDer<'_>],
        _: &ServerName<'_>,
        _: &[u8],
        _: UnixTime,
    ) -> Result<ServerCertVerified, Error> {
        if let Self::Component(anchors, wanted) = self {
            let presented = chain(end_entity, intermediates);
            let (name, _) = anchors
                .identify(&presented, Usage::Server, Moment::now())
                .map_err(refused)?;
            if name.component() != wanted {
                return Err(refused(Refusal::WrongPeer {
                    wanted: wanted.clone(),
                    got: name.component().to_owned(),
                }));
            }
        }
        Ok(ServerCertVerified::assertion())
    }

    fn verify_tls12_signature(
        &self,
        _: &[u8],
        _: &CertificateDer<'_>,
        _: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, Error> {
        Err(PeerIncompatible::Tls12NotOffered.into())
    }

    fn verify_tls13_signature(
        &self,
        message: &[u8],
        certificate: &CertificateDer<'_>,
        signature: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, Error> {
        verify_tls13_signature(message, certificate, signature, &ALGORITHMS)
    }

    fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
        ALGORITHMS.supported_schemes()
    }
}

/// What a server demands of its clients: a certificate of the installation, and perhaps one from
/// everybody.
#[derive(Debug)]
struct Clients {
    anchors: Arc<Anchors>,
    is_mandatory: bool,
}

impl ClientCertVerifier for Clients {
    fn client_auth_mandatory(&self) -> bool {
        self.is_mandatory
    }

    fn root_hint_subjects(&self) -> &[DistinguishedName] {
        &[]
    }

    fn verify_client_cert(
        &self,
        end_entity: &CertificateDer<'_>,
        intermediates: &[CertificateDer<'_>],
        _: UnixTime,
    ) -> Result<ClientCertVerified, Error> {
        self.anchors
            .identify(
                &chain(end_entity, intermediates),
                Usage::Client,
                Moment::now(),
            )
            .map_err(refused)?;
        Ok(ClientCertVerified::assertion())
    }

    fn verify_tls12_signature(
        &self,
        _: &[u8],
        _: &CertificateDer<'_>,
        _: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, Error> {
        Err(PeerIncompatible::Tls12NotOffered.into())
    }

    fn verify_tls13_signature(
        &self,
        message: &[u8],
        certificate: &CertificateDer<'_>,
        signature: &DigitallySignedStruct,
    ) -> Result<HandshakeSignatureValid, Error> {
        verify_tls13_signature(message, certificate, signature, &ALGORITHMS)
    }

    fn supported_verify_schemes(&self) -> Vec<SignatureScheme> {
        ALGORITHMS.supported_schemes()
    }
}

/// Returns the settings of a server that shows a certificate and checks those of its clients.
pub(crate) fn server(
    shown: Arc<Shown>,
    anchors: Arc<Anchors>,
    is_mandatory: bool,
) -> Result<Arc<ServerConfig>, Refusal> {
    let clients = Clients {
        anchors,
        is_mandatory,
    };
    let mut settings = ServerConfig::builder_with_provider(provider())
        .with_protocol_versions(&[&TLS13])
        .map_err(|error| unusable(&error))?
        .with_client_cert_verifier(Arc::new(clients))
        .with_cert_resolver(shown);
    settings.alpn_protocols = HTTP.iter().map(|name| name.to_vec()).collect();
    settings.session_storage = Arc::new(NoServerSessionStorage {});
    settings.send_tls13_tickets = 0;
    Ok(Arc::new(settings))
}

/// Returns the settings of a client, with a certificate of its own or without one.
pub(crate) fn client(
    demand: Demand,
    shown: Option<Arc<Shown>>,
    speaks_http: bool,
) -> Result<Arc<ClientConfig>, Refusal> {
    let builder = ClientConfig::builder_with_provider(provider())
        .with_protocol_versions(&[&TLS13])
        .map_err(|error| unusable(&error))?
        .dangerous()
        .with_custom_certificate_verifier(Arc::new(demand));
    let mut settings = match shown {
        Some(shown) => builder.with_client_cert_resolver(shown),
        None => builder.with_no_client_auth(),
    };
    if speaks_http {
        settings.alpn_protocols = HTTP.iter().map(|name| name.to_vec()).collect();
    }
    settings.resumption = Resumption::disabled();
    Ok(Arc::new(settings))
}

/// Returns why a handshake failed: the refusal of this side, or what the stack says.
pub(crate) fn failure(error: &io::Error) -> Refusal {
    let stack = error
        .get_ref()
        .and_then(|inner| inner.downcast_ref::<Error>());
    match stack {
        Some(Error::InvalidCertificate(CertificateError::Other(reason))) => reason
            .source()
            .and_then(|inner| inner.downcast_ref::<Refusal>())
            .cloned()
            .unwrap_or_else(|| Refusal::Untrusted(reason.to_string())),
        _ => Refusal::Unreachable(describe(error)),
    }
}

fn chain<'a>(
    first: &'a CertificateDer<'_>,
    others: &'a [CertificateDer<'_>],
) -> Vec<CertificateDer<'a>> {
    std::iter::once(first)
        .chain(others)
        .map(|certificate| CertificateDer::from(certificate.as_ref()))
        .collect()
}

/// Gives the stack a refusal of this crate, which it turns into an alert for the peer.
fn refused(refusal: Refusal) -> Error {
    CertificateError::Other(OtherError(Arc::new(refusal))).into()
}

fn unusable(error: &Error) -> Refusal {
    Refusal::Own(format!("TLS settings: {error}"))
}
