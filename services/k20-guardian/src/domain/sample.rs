//! A payment as K11 sends it when everything is in order. Tests change one thing at a time.

use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use http::{HeaderMap, HeaderName, HeaderValue, Method, Uri};
use mycelvion_jose_pq::{Algorithm, KeySet};
use mycelvion_trust::local_kernel::LocalKeys;
use mycelvion_wire::Timestamp;
use serde_json::{Value, json};

use super::rest::{Arrived, Asked};
use super::{receipt, token};
use crate::config::Document;

/// The document of the test installation.
pub const CONFIGURATION: &[u8] = include_bytes!("../../tests/configuration.json");

/// The payment that the body of the request asks for.
pub const PAYMENT: &str =
    r#"{"invoice":"2027-0042","currency":"EUR","amount_cents":120000,"creditor":"K-1001"}"#;

/// The ID of the token.
pub const TOKEN: &str = "019413b1-8a40-7000-8000-000000000001";

/// The hash of the parameters of the case "a payment" in the corpus of K11.
pub const PARAMS: &str = "sha256:d087be63ccf26733df6d6a77f8cdb28db9cbe6dbad2e3b65f63d3eccfe6d865c";

/// What K19 and K11 say about the payment.
pub struct Sample {
    /// The keys of both.
    pub keys: LocalKeys,
    /// The claims of the action token.
    pub claims: Value,
    /// The payload of the receipt.
    pub receipt: Value,
}

impl Sample {
    /// Returns a payment that was permitted now.
    pub fn new() -> Self {
        let keys = LocalKeys::default();
        keys.renew(token::PURPOSE, None).unwrap();
        keys.renew(receipt::PURPOSE, Some(Algorithm::Es256))
            .unwrap();
        let now = Timestamp::now();
        let issued = now.time().unix_timestamp();
        let claims = json!({
            "iss": "https://k19.test", "jti": TOKEN, "sub": "p-01h2xcejqtf2nbrexx3vqjhp41",
            "act": {"sub": "a-01h2xcejqtf2nbrexx3vqjhp41"}, "cnf": {"jkt": "x".repeat(43)},
            "area": "default", "purpose": "operations", "action": "payment.create",
            "tool": "erp-payments@3.2.0", "target": "erp:company-01", "mode": "write",
            "stp": {"pln": TOKEN, "n": 1, "att": 1, "tgt": "erp:company-01"}, "params": PARAMS,
            "decisions": {"k03": TOKEN, "k16": TOKEN, "k11": TOKEN},
            "versions": {"policy": "default@1", "rulebook": "1"},
            "epoch": 1, "iat": issued, "exp": issued + 180,
        });
        let receipt = json!({
            "token": TOKEN, "execution": TOKEN, "action": "payment.create",
            "target": "erp:company-01", "params": PARAMS,
            "content_hash":
                "sha256:fa98d4674a9af7ad769953660752707057e1e6dcce2b9a431a9f514ab6efc19f",
            "time": now, "gateway": "spiffe://test/k11",
        });
        Self {
            keys,
            claims,
            receipt,
        }
    }

    /// Returns the published keys of a purpose.
    pub fn published(&self, purpose: &str) -> KeySet {
        self.keys.published(purpose).unwrap().unwrap()
    }

    /// Returns the headers of K19 and K11.
    pub fn headers(&self) -> HeaderMap {
        let kind = "mycelvion-action+jwt";
        let token = self.keys.token(token::PURPOSE, kind, &self.claims).unwrap();
        let receipt = self.receipt.to_string();
        let set = self
            .keys
            .sign(receipt::PURPOSE, receipt.as_bytes())
            .unwrap();
        header(token::HEADER, &token)
            .into_iter()
            .chain(header(receipt::HEADER, &encoded(&json!(set))))
            .filter_map(|(name, value)| Some((name?, value)))
            .collect()
    }
}

/// Returns only one header.
pub fn header(name: HeaderName, value: &str) -> HeaderMap {
    HeaderMap::from_iter([(name, HeaderValue::from_str(value).unwrap())])
}

/// Returns the form of a signature set in a header.
pub fn encoded(set: &Value) -> String {
    URL_SAFE_NO_PAD.encode(set.to_string())
}

/// Returns what the guardian reads from the request itself.
pub fn asked() -> Asked {
    let mut headers = header(http::header::CONTENT_TYPE, "application/json");
    let correlation = HeaderName::from_static("x-request-reference");
    headers.insert(correlation, HeaderValue::from_static(TOKEN));
    let translator = Document::read(CONFIGURATION).unwrap().translator();
    let arrived = Arrived {
        method: &Method::POST,
        uri: &Uri::from_static("/companies/company-01/payments"),
        headers: &headers,
        body: PAYMENT.as_bytes(),
    };
    translator
        .unwrap()
        .read(arrived)
        .unwrap_or_else(|block| panic!("{block:?}"))
}
