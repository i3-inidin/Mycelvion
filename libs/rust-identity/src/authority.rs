//! Client of K22: enrolment, renewal, bundle and lists (contract `k22.certificates.v1`).

use std::time::Duration;

use bytes::Bytes;
use http::header::CONTENT_TYPE;
use http::{Method, Request, StatusCode, Uri};
use http_body_util::{BodyExt, Full, Limited};
use mycelvion_wire::read;
use rustls::pki_types::CertificateRevocationListDer;
use rustls::pki_types::pem::PemObject;
use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use tokio::time::timeout;

use crate::bundle::POST_QUANTUM;
use crate::connector::{self, Connector, Transport};
use crate::refusal::excerpt;
use crate::trust::Source;
use crate::{Pending, Refusal, SignedBundle};

/// The workload name of K22 itself.
pub(crate) const AUTHORITY: &str = "k22";

/// The only certificate profile of Mycelvion components (K22 LLD 3).
const PROFILE: &str = "mycelvion-component";

/// How long a call to K22 may take.
const CALL: Duration = Duration::from_secs(30);

/// The largest answer of K22 that is read; the largest one is a revocation list.
const MAX_ANSWER: usize = 4 << 20;

/// A certificate as K22 returns it, with the certificates of the authorities above it, in PEM.
#[derive(Debug, Clone, Deserialize)]
pub struct Issued {
    /// The certificate for the requested name and key.
    pub certificate: String,
    /// The certificates of the authorities.
    pub chain: Vec<String>,
}

/// Creates the next certificate of a component: the K22 client, or the authority itself inside a
/// test.
pub trait Issuer: Send + Sync {
    /// Issues a certificate for a request in PEM.
    fn issue<'a>(&'a self, request: &'a str) -> Pending<'a, Issued>;
}

/// The body of `enrolWithCredential`.
#[derive(Serialize)]
struct Enrol<'a> {
    credential: &'a str,
    csr: &'a str,
    profile: &'static str,
}

/// The body of `issueCertificate`.
#[derive(Serialize)]
struct Renew<'a> {
    profile: &'static str,
    csr: &'a str,
}

/// The list in an answer of K22.
#[derive(Deserialize)]
struct PublishedList {
    crl: String,
}

/// The reason in a refusal of K22.
#[derive(Deserialize)]
struct Reason {
    code: String,
}

/// Calls K22 for one installation.
pub(crate) struct AuthorityClient {
    /// The address of the installation's part of the K22 API, ending with a slash.
    prefix: String,
    transport: Transport,
}

impl AuthorityClient {
    /// Prepares calls over given connections.
    pub(crate) fn new(
        address: &str,
        installation: &str,
        connector: Connector,
    ) -> Result<Self, Refusal> {
        let is_https = address.parse::<Uri>().is_ok_and(|parsed| {
            parsed.scheme_str() == Some("https")
                && parsed.host().is_some_and(|host| !host.is_empty())
                && parsed.query().is_none()
        });
        if !is_https {
            return Err(Refusal::Authority(format!(
                "address of K22 {} is not an https URL",
                excerpt(address)
            )));
        }
        let base = address.trim_end_matches('/');
        Ok(Self {
            prefix: format!("{base}/v1/tenants/{installation}/"),
            transport: connector::transport(connector),
        })
    }

    /// Asks for the first certificate with a single-use credential.
    pub(crate) async fn enrol(&self, credential: &str, csr: &str) -> Result<Issued, Refusal> {
        let body = Enrol {
            credential,
            csr,
            profile: PROFILE,
        };
        self.post("credential-enrolments", &body).await
    }

    async fn post<T: DeserializeOwned>(
        &self,
        path: &str,
        body: &impl Serialize,
    ) -> Result<T, Refusal> {
        let body = serde_json::to_vec(body)
            .map_err(|_| Refusal::Authority("request cannot be written".to_owned()))?;
        self.call(Method::POST, path, body).await
    }

    async fn get<T: DeserializeOwned>(&self, path: &str) -> Result<T, Refusal> {
        self.call(Method::GET, path, Vec::new()).await
    }

    /// Sends one request and reads the answer.
    async fn call<T: DeserializeOwned>(
        &self,
        method: Method,
        path: &str,
        body: Vec<u8>,
    ) -> Result<T, Refusal> {
        let mut request = Request::builder()
            .method(method)
            .uri(format!("{}{path}", self.prefix));
        if !body.is_empty() {
            request = request.header(CONTENT_TYPE, "application/json");
        }
        let request = request
            .body(Full::from(body))
            .map_err(|error| Refusal::Authority(format!("prepare request: {error}")))?;
        let (status, media_type, body) = timeout(CALL, self.exchange(request))
            .await
            .map_err(|_| Refusal::Unreachable("K22 did not answer in time".to_owned()))??;
        if status.as_u16() >= 300 {
            let reason = read::<Reason>(&body).map_or_else(
                |_| "an unreadable reason".to_owned(),
                |reason| excerpt(&reason.code),
            );
            return Err(Refusal::Authority(format!("{reason} (status {status})")));
        }
        if !media_type.starts_with("application/json") {
            return Err(Refusal::Authority("answer is not JSON".to_owned()));
        }
        read(&body).map_err(|error| Refusal::Authority(format!("answer: {error}")))
    }

    /// Returns status, media type and body of the answer to a request.
    async fn exchange(
        &self,
        request: Request<Full<Bytes>>,
    ) -> Result<(StatusCode, String, Bytes), Refusal> {
        let answer = self.transport.request(request).await;
        let (head, body) = answer
            .map_err(|error| Refusal::behind(&error))?
            .into_parts();
        let body = Limited::new(body, MAX_ANSWER)
            .collect()
            .await
            .map_err(|error| Refusal::Unreachable(format!("answer of K22 broke off: {error}")))?;
        let media_type = head
            .headers
            .get(CONTENT_TYPE)
            .and_then(|value| value.to_str().ok())
            .unwrap_or_default()
            .to_owned();
        Ok((head.status, media_type, body.to_bytes()))
    }
}

impl Source for AuthorityClient {
    fn bundle(&self) -> Pending<'_, SignedBundle> {
        Box::pin(async move { self.get(&format!("bundles/{POST_QUANTUM}")).await })
    }

    fn revocation_list<'a>(&'a self, authority: &'a str, partition: u16) -> Pending<'a, Vec<u8>> {
        Box::pin(async move {
            let path = format!("authorities/{authority}/lists/{partition}");
            let list: PublishedList = self.get(&path).await?;
            CertificateRevocationListDer::from_pem_slice(list.crl.as_bytes())
                .map(|der| der.to_vec())
                .map_err(|_| Refusal::Authority("revocation list is not PEM".to_owned()))
        })
    }
}

impl Issuer for AuthorityClient {
    /// Asks for the next certificate with the current one.
    fn issue<'a>(&'a self, request: &'a str) -> Pending<'a, Issued> {
        Box::pin(async move {
            let body = Renew {
                profile: PROFILE,
                csr: request,
            };
            self.post("certificates", &body).await
        })
    }
}
