//! The TLS settings of a component: 1.3, `X25519MLKEM768`, ML-DSA-65 and nothing else.

use std::sync::Arc;

use rustls::client::WebPkiServerVerifier;
use rustls::crypto::{CryptoProvider, SupportedKxGroup, WebPkiSupportedAlgorithms, aws_lc_rs};
use rustls::pki_types::SignatureVerificationAlgorithm;
use rustls::server::WebPkiClientVerifier;
use rustls::version::TLS13;
use rustls::{ClientConfig, RootCertStore, ServerConfig, SignatureScheme};

use crate::certificates::{Authority, Holder};

/// Any error; the tests only ask whether something works.
pub type Failure = Box<dyn std::error::Error + Send + Sync>;

/// The one signature algorithm of component certificates.
static ML_DSA_65: &[&dyn SignatureVerificationAlgorithm] = &[webpki::aws_lc_rs::ML_DSA_65];

/// The same algorithm by its name in TLS.
static SCHEMES: &[(SignatureScheme, &[&dyn SignatureVerificationAlgorithm])] =
    &[(SignatureScheme::ML_DSA_65, ML_DSA_65)];

/// The cryptography of a component: no classical key exchange and no classical signature.
#[must_use]
pub fn post_quantum() -> Arc<CryptoProvider> {
    Arc::new(CryptoProvider {
        kx_groups: vec![aws_lc_rs::kx_group::X25519MLKEM768],
        signature_verification_algorithms: WebPkiSupportedAlgorithms {
            all: ML_DSA_65,
            mapping: SCHEMES,
        },
        ..aws_lc_rs::default_provider()
    })
}

/// The cryptography of a program that still offers only classical key exchange.
#[must_use]
pub fn classical(group: &'static dyn SupportedKxGroup) -> Arc<CryptoProvider> {
    Arc::new(CryptoProvider {
        kx_groups: vec![group],
        ..aws_lc_rs::default_provider()
    })
}

/// Settings of a server that asks every client for a certificate.
///
/// # Errors
///
/// Returns an error when `rustls` does not accept the certificates.
pub fn server(
    provider: Arc<CryptoProvider>,
    authority: &Authority,
    own: &Holder,
) -> Result<Arc<ServerConfig>, Failure> {
    let clients =
        WebPkiClientVerifier::builder_with_provider(roots(authority)?, Arc::clone(&provider))
            .build()?;
    let config = ServerConfig::builder_with_provider(provider)
        .with_protocol_versions(&[&TLS13])?
        .with_client_cert_verifier(clients)
        .with_single_cert(own.chain(), own.key())?;
    Ok(Arc::new(config))
}

/// Settings of a client, with its certificate or without one.
///
/// # Errors
///
/// Returns an error when `rustls` does not accept the certificates.
pub fn client(
    provider: Arc<CryptoProvider>,
    authority: &Authority,
    own: Option<&Holder>,
) -> Result<Arc<ClientConfig>, Failure> {
    let servers =
        WebPkiServerVerifier::builder_with_provider(roots(authority)?, Arc::clone(&provider))
            .build()?;
    let builder = ClientConfig::builder_with_provider(provider)
        .with_protocol_versions(&[&TLS13])?
        .with_webpki_verifier(servers);
    let config = match own {
        Some(own) => builder.with_client_auth_cert(own.chain(), own.key())?,
        None => builder.with_no_client_auth(),
    };
    Ok(Arc::new(config))
}

/// Trust in one authority.
fn roots(authority: &Authority) -> Result<Arc<RootCertStore>, Failure> {
    let mut roots = RootCertStore::empty();
    roots.add(authority.certificate())?;
    Ok(Arc::new(roots))
}
