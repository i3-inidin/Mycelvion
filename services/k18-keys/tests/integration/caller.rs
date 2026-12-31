//! A component that calls the unit, if need be for a person.

use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use http::header::LOCATION;
use http::{HeaderMap, Method, Request};
use http_body_util::{BodyExt, Full};
use mycelvion_callctx::Call;
use mycelvion_callctx::local_issuer::{LocalKey, claims, header};
use mycelvion_identity::{Identity, Transport};
use mycelvion_jose_pq::{Algorithm, Draft, KeySet};
use mycelvion_mldsa_mu::representative;
use mycelvion_wire::Id;
use serde_json::{Value, json};

/// A component with its certificate. All its calls belong to one run.
pub struct Caller {
    transport: Transport,
    address: String,
    /// The run of its calls.
    pub run: Id,
    /// The token of a person, and the key it is bound to.
    token: Option<(String, LocalKey)>,
}

impl Caller {
    /// Lets a component call the unit at an address.
    pub fn new(identity: &Identity, address: &str) -> Self {
        Self {
            transport: identity.transport("k18").unwrap(),
            address: address.to_owned(),
            run: Id::generate(),
            token: None,
        }
    }

    /// Lets it call for a person from now on. K02 issues the token with the key that the unit has
    /// for it.
    pub async fn acting_for(self, person: &str, k02: &Self) -> Self {
        let key = LocalKey::new("").unwrap();
        let keys = k02.keys("/v1/jwks/k02.access-token").await;
        let signer = keys.active(Algorithm::MlDsa65).unwrap();
        let claims = claims("https://k02.test", "k18", person, &key).to_string();
        let draft = Draft::new(&header(signer), claims.as_bytes()).unwrap();
        let mu = representative(signer.raw(), draft.input()).unwrap();
        let order = json!({"purpose": "k02.access-token", "algorithm": "ML-DSA-65",
            "key": signer.key_id(), "mu": URL_SAFE_NO_PAD.encode(mu)});
        let answer = k02.post("/v1/sign", &order).await.unwrap();
        let signature = answer["signature"].as_str().unwrap();
        let token = draft.finish(&URL_SAFE_NO_PAD.decode(signature).unwrap());
        Self {
            token: Some((token, key)),
            ..self
        }
    }

    /// Reads a key set.
    pub async fn keys(&self, path: &str) -> KeySet {
        let keys = self.get(path).await.unwrap();
        KeySet::parse(keys.to_string().as_bytes()).unwrap()
    }

    /// Asks for something and returns the answer, or the code of the problem.
    pub async fn get(&self, path: &str) -> Result<Value, String> {
        let answer = self.send(Method::GET, path, String::new()).await;
        answer.map(|(_, body)| body)
    }

    /// Orders something and returns the answer, or the code of the problem.
    pub async fn post(&self, path: &str, order: &Value) -> Result<Value, String> {
        let answer = self.send(Method::POST, path, order.to_string()).await;
        answer.map(|(_, body)| body)
    }

    /// Orders something that goes on after the answer, and returns also where to ask for it.
    pub async fn accepted(&self, path: &str, order: &Value) -> Result<(String, Value), String> {
        let answer = self.send(Method::POST, path, order.to_string()).await;
        answer.map(|(headers, body)| {
            let place = headers[LOCATION].to_str().unwrap().to_owned();
            (place, body)
        })
    }

    /// Starts something that needs no order, and returns the answer or the code of the problem.
    pub async fn start(&self, path: &str) -> Result<Value, String> {
        let answer = self.send(Method::POST, path, String::new()).await;
        answer.map(|(_, body)| body)
    }

    async fn send(
        &self,
        method: Method,
        path: &str,
        body: String,
    ) -> Result<(HeaderMap, Value), String> {
        let address = format!("{}{path}", self.address);
        let has_body = !body.is_empty();
        let mut request = Request::new(Full::from(body));
        *request.uri_mut() = address.parse().unwrap();
        let headers = request.headers_mut();
        let call = Call {
            run: self.run.clone(),
            ..Call::start("operations")
        };
        call.write(headers).unwrap();
        if has_body {
            headers.insert("content-type", "application/json".parse().unwrap());
        }
        if let Some((token, key)) = &self.token {
            key.authorize(&method, &address, token, headers).unwrap();
        }
        *request.method_mut() = method;
        let answer = self.transport.request(request).await.unwrap();
        let (head, body) = answer.into_parts();
        let body = body.collect().await.unwrap().to_bytes();
        let body: Value = serde_json::from_slice(&body).unwrap();
        if head.status.is_success() {
            Ok((head.headers, body))
        } else {
            Err(body["code"].as_str().unwrap().to_owned())
        }
    }
}
