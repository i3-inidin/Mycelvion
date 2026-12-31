//! A tool behind the guardian: a server with an authority of its own. It keeps every request as it
//! came over the connection, and answers what the test wants.

use std::future::pending;
use std::mem;
use std::sync::{Arc, Mutex};

use rcgen::{
    BasicConstraints, CertificateParams, CertifiedIssuer, IsCa, KeyPair, PKCS_ECDSA_P256_SHA256,
    SignatureAlgorithm, date_time_ymd,
};
use rustls::ServerConfig;
use rustls::crypto::SupportedKxGroup;
use rustls::crypto::aws_lc_rs::{default_provider, kx_group};
use rustls::pki_types::PrivatePkcs8KeyDer;
use rustls::version::TLS13;
use tokio::io::{AsyncRead, AsyncReadExt, AsyncWriteExt};
use tokio::net::{TcpListener, TcpStream};
use tokio_rustls::TlsAcceptor;

/// What a tool answers that has done its work.
pub const DONE: &str = "HTTP/1.1 201 Created\r\ncontent-type: application/json\r\n\
    content-length: 17\r\n\r\n{\"id\":\"P-2027-7\"}";

/// How a tool proves who it is, and what its TLS can do.
pub struct Proof {
    /// The algorithm of its keys and of those of its authority.
    pub algorithm: &'static SignatureAlgorithm,
    /// The name in its certificate.
    pub name: &'static str,
    /// Its groups for the key exchange.
    pub groups: Vec<&'static dyn SupportedKxGroup>,
    /// Whether the time of its certificate is over.
    pub has_expired: bool,
}

impl Default for Proof {
    /// The usual tool: a classical certificate, but a post-quantum key exchange.
    fn default() -> Self {
        Self {
            algorithm: &PKCS_ECDSA_P256_SHA256,
            name: "localhost",
            groups: vec![kx_group::X25519MLKEM768],
            has_expired: false,
        }
    }
}

impl Proof {
    /// Creates the certificates. Returns the TLS of the server, and its authority in PEM.
    fn create(self) -> (TlsAcceptor, String) {
        let key = || KeyPair::generate_for(self.algorithm).unwrap();
        let mut root = CertificateParams::default();
        root.is_ca = IsCa::Ca(BasicConstraints::Unconstrained);
        let root = CertifiedIssuer::self_signed(root, key()).unwrap();
        let mut own = CertificateParams::new([self.name.to_owned()]).unwrap();
        if self.has_expired {
            own.not_after = date_time_ymd(2026, 1, 1);
        }
        let own_key = key();
        let own = own.signed_by(&own_key, &root).unwrap();
        let own_key = PrivatePkcs8KeyDer::from(own_key.serialize_der());

        let mut provider = default_provider();
        provider.kx_groups = self.groups;
        let settings = ServerConfig::builder_with_provider(Arc::new(provider))
            .with_protocol_versions(&[&TLS13])
            .unwrap()
            .with_no_client_auth()
            .with_single_cert(vec![own.der().clone()], own_key.into())
            .unwrap();
        (TlsAcceptor::from(Arc::new(settings)), root.pem())
    }
}

/// A running tool.
pub struct Target {
    /// Where it is, as host:port.
    pub address: String,
    /// The certificate of its authority, in PEM.
    pub anchor: String,
    kept: Arc<Kept>,
}

struct Kept {
    arrived: Mutex<Vec<String>>,
    says: Mutex<Option<String>>,
}

impl Target {
    /// Starts a tool that does what it is asked for.
    pub async fn start(proof: Proof) -> Self {
        let (acceptor, anchor) = proof.create();
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let address = format!("localhost:{}", listener.local_addr().unwrap().port());
        let kept = Arc::new(Kept {
            arrived: Mutex::default(),
            says: Mutex::new(Some(DONE.to_owned())),
        });
        let serving = Arc::clone(&kept);
        tokio::spawn(async move {
            loop {
                let (stream, _) = listener.accept().await.unwrap();
                tokio::spawn(serve(stream, acceptor.clone(), Arc::clone(&serving)));
            }
        });
        Self {
            address,
            anchor,
            kept,
        }
    }

    /// Changes its answer. After the answer it ends the connection; without one it keeps silent.
    pub fn says(&self, answer: Option<&str>) {
        *self.kept.says.lock().unwrap() = answer.map(str::to_owned);
    }

    /// Returns the requests that have arrived since the last question, byte by byte.
    pub fn arrived(&self) -> Vec<String> {
        mem::take(&mut *self.kept.arrived.lock().unwrap())
    }
}

/// Serves one connection, which carries one request.
async fn serve(stream: TcpStream, acceptor: TlsAcceptor, kept: Arc<Kept>) {
    // A guardian that does not trust the tool ends the handshake, and one that finds a reason to
    // stop sends nothing.
    let Ok(mut stream) = acceptor.accept(stream).await else {
        return;
    };
    let Some(request) = read(&mut stream).await else {
        return;
    };
    kept.arrived.lock().unwrap().push(request);
    let says = kept.says.lock().unwrap().clone();
    let Some(answer) = says else {
        return pending().await;
    };
    // The guardian does not read more than it takes.
    if stream.write_all(answer.as_bytes()).await.is_ok() {
        stream.shutdown().await.ok();
    }
}

/// Reads a whole request, or nothing when the connection ends before.
async fn read(stream: &mut (impl AsyncRead + Unpin)) -> Option<String> {
    let mut bytes = Vec::new();
    while stream.read_buf(&mut bytes).await.is_ok_and(|read| read > 0) {
        let text = String::from_utf8(bytes.clone()).unwrap();
        let Some((head, body)) = text.split_once("\r\n\r\n") else {
            continue;
        };
        let mut lines = head.lines();
        let length = lines.find_map(|line| line.strip_prefix("content-length: "));
        if length.map_or(0, |length| length.parse().unwrap()) == body.len() {
            return Some(text);
        }
    }
    None
}
