//! The connection to the tool (K20 LLD 5.1): TLS 1.3 to a server whose certificate comes from the
//! configured trust anchor. Each connection carries one request, and no request goes out twice.

use std::sync::Arc;
use std::time::Duration;

use bytes::Bytes;
use http::header::{ACCEPT, ACCEPT_ENCODING, CONNECTION, CONTENT_TYPE, HOST, USER_AGENT};
use http::{HeaderValue, Request, Response, StatusCode, Uri};
use http_body_util::{BodyExt, Full, Limited};
use hyper::client::conn::http1::{self, SendRequest};
use hyper_util::rt::TokioIo;
use mycelvion_callctx::Pending;
use mycelvion_contract::{Catalogue, Cause, Problem};
use rustls::client::Resumption;
use rustls::crypto::aws_lc_rs::{self, kx_group};
use rustls::pki_types::pem::PemObject;
use rustls::pki_types::{CertificateDer, ServerName};
use rustls::version::TLS13;
use rustls::{ClientConfig, ClientConnection, NamedGroup, RootCertStore};
use tokio::net::TcpStream;
use tokio::time::timeout;
use tokio_rustls::TlsConnector;
use tokio_util::task::AbortOnDropHandle;
use x509_parser::certificate::X509Certificate;
use x509_parser::prelude::FromDer;

use crate::domain::ports::{Connection, Way};
use crate::domain::rest::Onward;

/// The time for a connection with its handshake.
const CONNECT: Duration = Duration::from_secs(5);

/// The largest answer of a tool.
const MAX_ANSWER: usize = 1 << 20;

/// The port when the address names none.
const HTTPS: u16 = 443;

/// The post-quantum algorithms of certificates: ML-DSA-44, -65 and -87.
const ML_DSA: [&str; 3] = [
    "2.16.840.1.101.3.4.3.17",
    "2.16.840.1.101.3.4.3.18",
    "2.16.840.1.101.3.4.3.19",
];

/// Learns of every handshake that is not post-quantum throughout, and in which part: `key-exchange`
/// or `certificate`.
pub type Classical = Box<dyn Fn(&'static str) + Send + Sync>;

/// Where the tool is, and how it proves that it is the tool.
#[derive(Debug, Clone, Copy)]
pub struct Destination<'a> {
    /// The base address.
    pub address: &'a str,
    /// The certificates of the only authorities that may vouch for the tool, in PEM.
    pub trust_anchor: &'a str,
    /// Whether a key exchange without a post-quantum part is allowed.
    pub classical_tls: bool,
}

/// Opens connections to one tool.
pub struct Connector {
    host: String,
    port: u16,
    name: ServerName<'static>,
    /// Host and port as the tool reads them in the header `Host`.
    authority: HeaderValue,
    tls: TlsConnector,
    classical: Classical,
    catalogue: Arc<Catalogue>,
}

impl Connector {
    /// Prepares the connections to a tool.
    ///
    /// # Errors
    ///
    /// Returns what is wrong with its address or its trust anchor.
    pub fn new(
        to: Destination<'_>,
        catalogue: Arc<Catalogue>,
        classical: Classical,
    ) -> Result<Self, Cause> {
        let address: Uri = to.address.parse()?;
        let (Some(host), Some(authority)) = (address.host(), address.authority()) else {
            return Err("the address of the tool names no host".into());
        };
        let port = match address.port_u16() {
            Some(port) => port,
            None if authority.as_str() == host => HTTPS,
            None => return Err("the address of the tool has an impossible port".into()),
        };
        Ok(Self {
            host: host.to_owned(),
            port,
            name: ServerName::try_from(host.to_owned())?,
            authority: HeaderValue::from_str(authority.as_str())?,
            tls: TlsConnector::from(Arc::new(settings(to)?)),
            classical,
            catalogue,
        })
    }

    async fn connect(&self) -> Result<Opened, Cause> {
        let stream = TcpStream::connect((self.host.as_str(), self.port)).await?;
        stream.set_nodelay(true)?;
        let stream = self.tls.connect(self.name.clone(), stream).await?;
        for part in classical_parts(stream.get_ref().1) {
            (self.classical)(part);
        }
        let (sender, connection) = http1::handshake(TokioIo::new(stream)).await?;
        Ok(Opened {
            sender,
            // Whoever waits for the answer learns of an error, too.
            carrier: AbortOnDropHandle::new(tokio::spawn(connection)),
            authority: self.authority.clone(),
            catalogue: Arc::clone(&self.catalogue),
        })
    }
}

/// Returns the TLS settings of the guardian. Sessions are never resumed, so that every connection
/// checks the certificate of the tool.
fn settings(to: Destination<'_>) -> Result<ClientConfig, Cause> {
    let mut provider = aws_lc_rs::default_provider();
    provider.kx_groups = vec![kx_group::X25519MLKEM768];
    if to.classical_tls {
        let classical = [kx_group::X25519, kx_group::SECP256R1, kx_group::SECP384R1];
        provider.kx_groups.extend(classical);
    }
    let anchors = anchors(to.trust_anchor);
    let anchors = anchors.map_err(|error| format!("the trust anchor of the tool: {error}"))?;
    let mut settings = ClientConfig::builder_with_provider(Arc::new(provider))
        .with_protocol_versions(&[&TLS13])?
        .with_root_certificates(anchors)
        .with_no_client_auth();
    settings.alpn_protocols = vec![b"http/1.1".to_vec()];
    settings.resumption = Resumption::disabled();
    Ok(settings)
}

/// Reads the certificates of a trust anchor. One that cannot be read is a mistake of the document.
fn anchors(text: &str) -> Result<RootCertStore, Cause> {
    let mut anchors = RootCertStore::empty();
    for certificate in CertificateDer::pem_slice_iter(text.as_bytes()) {
        anchors.add(certificate?)?;
    }
    if anchors.is_empty() {
        return Err("there is no certificate in it".into());
    }
    Ok(anchors)
}

/// Names the parts of a finished handshake that a quantum computer could break.
fn classical_parts(connection: &ClientConnection) -> Vec<&'static str> {
    let mut parts = Vec::new();
    let group = connection.negotiated_key_exchange_group();
    if group.is_none_or(|group| group.name() != NamedGroup::X25519MLKEM768) {
        parts.push("key-exchange");
    }
    let shown = connection.peer_certificates().unwrap_or_default();
    if shown.is_empty() || !shown.iter().all(is_post_quantum) {
        parts.push("certificate");
    }
    parts
}

/// Reports whether a certificate has an ML-DSA key and was signed with one.
fn is_post_quantum(certificate: &CertificateDer<'_>) -> bool {
    let read = X509Certificate::from_der(certificate);
    read.is_ok_and(|(_, read)| {
        let used = [&read.public_key().algorithm, &read.signature_algorithm];
        let mut used = used.iter().map(|used| used.algorithm.to_id_string());
        used.all(|algorithm| ML_DSA.contains(&algorithm.as_str()))
    })
}

impl Way for Connector {
    fn open(&self) -> Pending<'_, Result<Box<dyn Connection>, Problem>> {
        Box::pin(async {
            let opened = timeout(CONNECT, self.connect()).await;
            let opened = opened.unwrap_or_else(|_| Err("no connection in time".into()));
            match opened {
                Ok(opened) => Ok(Box::new(opened) as Box<dyn Connection>),
                Err(error) => Err(self.catalogue.problem("unavailable.target").because(error)),
            }
        })
    }
}

/// An open connection to the tool.
struct Opened {
    sender: SendRequest<Full<Bytes>>,
    /// Carries the bytes. The connection ends with it.
    carrier: AbortOnDropHandle<hyper::Result<()>>,
    authority: HeaderValue,
    catalogue: Arc<Catalogue>,
}

impl Connection for Opened {
    fn send(
        self: Box<Self>,
        request: Onward,
        within: Duration,
    ) -> Pending<'static, Result<Response<Bytes>, Problem>> {
        Box::pin(async move {
            let Self {
                mut sender,
                carrier,
                authority,
                catalogue,
            } = *self;
            let answer = exchange(&mut sender, rebuilt(request, authority));
            let answer = timeout(within, answer).await;
            drop(carrier);
            let answer = answer.unwrap_or_else(|_| Err("no complete answer in time".into()));
            answer.map_err(|error| catalogue.problem("unavailable.no_answer").because(error))
        })
    }
}

/// Sends the request and reads the whole answer.
async fn exchange(
    sender: &mut SendRequest<Full<Bytes>>,
    request: Request<Full<Bytes>>,
) -> Result<Response<Bytes>, Cause> {
    let (head, body) = sender.send_request(request).await?.into_parts();
    if head.status == StatusCode::SWITCHING_PROTOCOLS {
        return Err("the tool wants to go on with another protocol".into());
    }
    let body = Limited::new(body, MAX_ANSWER).collect().await?;
    Ok(Response::from_parts(head, body.to_bytes()))
}

/// Makes the request of what the guardian has checked. Everything about the connection is its own.
fn rebuilt(onward: Onward, authority: HeaderValue) -> Request<Full<Bytes>> {
    let mut headers = onward.headers;
    headers.insert(HOST, authority);
    let mut own = vec![
        (ACCEPT, "application/json"),
        (ACCEPT_ENCODING, "identity"),
        (CONNECTION, "close"),
        (USER_AGENT, "mycelvion-guardian"),
    ];
    if onward.body.is_some() {
        own.push((CONTENT_TYPE, "application/json"));
    }
    for (name, value) in own {
        headers.insert(name, HeaderValue::from_static(value));
    }
    let mut request = Request::new(Full::from(onward.body.unwrap_or_default()));
    *request.method_mut() = onward.method;
    *request.uri_mut() = onward.path.into();
    *request.headers_mut() = headers;
    request
}
