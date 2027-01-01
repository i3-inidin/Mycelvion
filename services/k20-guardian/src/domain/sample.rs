//! A payment as K11 sends it when everything is in order, and rule documents as K11 signs them.
//! Tests change one thing at a time.

use std::collections::HashMap;

use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use http::{HeaderMap, HeaderName, HeaderValue, Method, Uri};
use mycelvion_jose_pq::{Algorithm, KeySet};
use mycelvion_trust::local_kernel::LocalKeys;
use mycelvion_wire::{Hash, Timestamp, canonical};
use serde_json::{Value, json};

use super::rest::{Arrived, Asked, Translator};
use super::rulebook::{self, Book, Unfit};
use super::{receipt, token};
use crate::config::Document;

/// The document of the test installation.
pub const CONFIGURATION: &[u8] = include_bytes!("../../tests/configuration.json");

/// Version 1 of the prohibition that K11 ships, without its tests.
const SHIPPED: &str = include_str!("../../tests/shipped-prohibition.json");

/// The path of the request.
pub const PATH: &str = "/companies/company-01/payments";

/// The payment that the body of the request asks for.
pub const PAYMENT: &str =
    r#"{"invoice":"2027-0042","currency":"EUR","amount_cents":120000,"creditor":"K-1001"}"#;

/// The ID of the token.
pub const TOKEN: &str = "019413b1-8a40-7000-8000-000000000001";

/// The hash of the parameters of the case "a payment" in the corpus of K11.
pub const PARAMS: &str = "sha256:d087be63ccf26733df6d6a77f8cdb28db9cbe6dbad2e3b65f63d3eccfe6d865c";

/// A request in the making.
pub struct Sent {
    /// The method.
    pub method: Method,
    /// The path and the query.
    pub uri: Uri,
    /// Every header.
    pub headers: HeaderMap,
    /// The body.
    pub body: Vec<u8>,
}

impl Sent {
    /// Returns the request as the guardian gets it.
    pub fn arrived(&self) -> Arrived<'_> {
        Arrived {
            method: &self.method,
            uri: &self.uri,
            headers: &self.headers,
            body: &self.body,
        }
    }
}

/// Returns the request for the payment without token and receipt.
pub fn payment() -> Sent {
    let headers = [
        ("content-type", "application/json"),
        ("content-length", "82"),
        ("host", "k20"),
        ("user-agent", "Go-http-client/1.1"),
        ("accept-encoding", "gzip"),
        ("authorization", "Bearer sample"),
        ("x-request-reference", TOKEN),
        ("mycelvion-purpose", "system.tool-call"),
        ("traceparent", "00-1-2-01"),
    ];
    let named = |(name, value)| {
        let name = HeaderName::from_static(name);
        (name, HeaderValue::from_static(value))
    };
    Sent {
        method: Method::POST,
        uri: Uri::from_static(PATH),
        headers: headers.into_iter().map(named).collect(),
        body: PAYMENT.into(),
    }
}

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

    /// Gives K19 and K11 new keys in place of theirs, as after an emergency rotation, and returns
    /// what K18 has published before.
    pub fn renew(&self) -> HashMap<&'static str, KeySet> {
        let purposes = [
            (token::PURPOSE, None),
            (receipt::PURPOSE, Some(Algorithm::Es256)),
        ];
        let renewed = purposes.map(|(purpose, classical)| {
            let old = self.published(purpose);
            self.keys.renew(purpose, classical).unwrap();
            (purpose, old)
        });
        renewed.into()
    }

    /// Returns the published keys of a purpose.
    pub fn published(&self, purpose: &str) -> KeySet {
        self.keys.published(purpose).unwrap().unwrap()
    }

    /// Returns the request for the payment with everything that K19 and K11 say about it.
    pub fn request(&self) -> Sent {
        let mut sent = payment();
        sent.headers.extend(self.headers());
        sent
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

/// Returns the translator of the test installation.
pub fn translator() -> Translator {
    let document = Document::read(CONFIGURATION).unwrap();
    document.translator().unwrap()
}

/// Returns what the guardian reads from the request itself.
pub fn asked() -> Asked {
    let read = translator().read(payment().arrived());
    read.unwrap_or_else(|block| panic!("{block:?}"))
}

/// Signs rule documents like K11.
pub struct RuleSigner(LocalKeys);

impl RuleSigner {
    /// Returns one with new keys.
    pub fn new() -> Self {
        let keys = LocalKeys::default();
        let edwards = Some(Algorithm::EdDsa);
        keys.renew(rulebook::PURPOSE, edwards).unwrap();
        Self(keys)
    }

    /// Returns the first version of a rule document that is in force.
    pub fn document(&self, content: &Value) -> Value {
        let hash = Hash::sha256(&canonical(content).unwrap());
        let area = content["area"].as_str().unwrap_or_default();
        let signed = json!({"area": area, "hash": hash, "id": content["id"], "version": 1});
        let signature = self.0.sign(rulebook::PURPOSE, &canonical(&signed).unwrap());
        json!({
            "content": content, "version": 1, "state": "active", "hash": hash,
            "signature": signature.unwrap().detach(),
        })
    }

    /// Returns the shipped prohibition as K11 gives it out.
    pub fn shipped(&self) -> Value {
        self.document(&serde_json::from_str(SHIPPED).unwrap())
    }

    /// Puts prohibitions in force, the shipped one first.
    pub fn in_force(&self, contents: &[Value]) -> Book {
        let mut documents = vec![self.shipped()];
        documents.extend(contents.iter().map(|content| self.document(content)));
        self.book(documents).unwrap()
    }

    /// Takes over a list of documents.
    pub fn book(&self, documents: Vec<Value>) -> Result<Book, Unfit> {
        let keys = self.0.published(rulebook::PURPOSE).unwrap().unwrap();
        let documents = serde_json::from_value(Value::Array(documents));
        Book::new(documents.unwrap(), &keys)
    }
}

/// Returns the content of a prohibition for every action.
pub fn prohibition(id: &str, rule: &str) -> Value {
    json!({
        "id": id, "tier": "default", "type": "prohibition", "title": "A rule of a test",
        "reason_code": "test", "owner": "test", "action_types": ["*"],
        "rego": format!("package rule\n{rule}\n"),
    })
}
