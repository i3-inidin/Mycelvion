//! Each single check of K02 LLD 4.3 has a case that fails it.

use std::sync::Arc;
use std::time::Duration;

use http::header::AUTHORIZATION;
use http::request::Parts;
use http::{Method, Request};
use mycelvion_contract::Cause;
use mycelvion_jose_pq::KeySet;
use mycelvion_wire::{Id, Pseudonym, Timestamp};
use serde_json::{Value, json};

use super::{Cutoffs, TokenFault, TokenKeys, Verifier};
use crate::local_issuer::{LocalIssuer, LocalKey, claims, header};
use crate::proof::PROOF;
use crate::{Pending, Token};

const ISSUER: &str = "https://id.test";
const PERSON: &str = "p-01jx7k3m9q2w5e8r1t4y6u0i3a";
const AGENT: &str = "a-01jx7m2c4v6b8n0m1k3j5h7g9f";
const ADDRESS: &str = "https://k18.test/v1/unwrap";

/// An issuer, a caller with its key, and a verifier.
struct Setup {
    issuer: Arc<LocalIssuer>,
    caller: LocalKey,
    verifier: Verifier,
}

impl Setup {
    fn new() -> Self {
        let issuer = Arc::new(LocalIssuer::new().unwrap());
        let (keys, cutoffs) = (Arc::clone(&issuer), Arc::clone(&issuer));
        Self {
            verifier: Verifier::new(ISSUER, "k18", keys, cutoffs).unwrap(),
            caller: LocalKey::new("").unwrap(),
            issuer,
        }
    }

    fn claims(&self) -> Value {
        claims(ISSUER, "k18", PERSON, &self.caller)
    }

    /// Returns the claims of an agent's token for one step.
    fn agent_claims(&self) -> Value {
        let mut claims = self.claims();
        claims["act"] = json!({"sub": AGENT, "rt": Id::generate()});
        claims["del"] = json!(Id::generate());
        claims["aut"] = json!("supervised");
        claims["stp"] = json!({"pln": Id::generate(), "n": 1, "att": 1});
        claims["exp"] = json!(claims["iat"].as_i64().unwrap() + 30);
        claims
    }

    /// Returns a request with a token and a valid proof.
    fn request(&self, token: &str) -> Parts {
        let request = Request::post(format!("{ADDRESS}?limit=5"));
        let (mut parts, ()) = request.body(()).unwrap().into_parts();
        self.caller
            .authorize(&Method::POST, ADDRESS, token, &mut parts.headers)
            .unwrap();
        parts
    }

    async fn verify(&self, claims: &Value) -> Result<Option<Token>, TokenFault> {
        let token = self.issuer.issue(claims).unwrap();
        self.verifier.verify(&self.request(&token)).await
    }
}

/// What happens to a request on its way.
type Change<'a> = &'a dyn Fn(&mut Parts);

/// Returns the reason of a refusal.
fn refusal(outcome: Result<Option<Token>, TokenFault>) -> String {
    match outcome {
        Err(TokenFault::Refused(reason)) => reason,
        Err(other) => panic!("not refused, but {other}"),
        Ok(token) => panic!("accepted: {token:?}"),
    }
}

#[tokio::test]
async fn a_valid_token_gives_its_claims() {
    let setup = Setup::new();
    let token = setup.verify(&setup.agent_claims()).await.unwrap().unwrap();
    assert_eq!(token.subject.as_str(), PERSON);
    let actors: Vec<&str> = token.actors().map(|actor| actor.subject.as_str()).collect();
    assert_eq!(actors, [AGENT]);
    assert_eq!(token.agent().map(Pseudonym::as_str), Some(AGENT));
    let (without, ()) = Request::get(ADDRESS).body(()).unwrap().into_parts();
    assert!(setup.verifier.verify(&without).await.unwrap().is_none());
}

#[tokio::test]
async fn a_token_that_fails_a_check_is_refused() {
    let setup = Setup::new();
    let now = Timestamp::now().time().unix_timestamp();
    let cases: [(&str, Value, &str); 8] = [
        ("iss", json!("https://id.other"), "another issuer"),
        ("aud", json!("k10"), "it is for k10"),
        ("exp", json!(now - 31), "expired"),
        ("iat", json!(now + 120), "issued in the future"),
        ("exp", json!(now + 3600), "valid for too long"),
        ("cnf", json!({"jkt": "A".repeat(43)}), "unknown key"),
        ("act", json!({"sub": AGENT}), "does not match the contract"),
        ("sub", json!("alice"), "does not match the contract: /sub"),
    ];
    for (claim, value, reason) in cases {
        let mut claims = setup.claims();
        claims[claim] = value;
        let refused = refusal(setup.verify(&claims).await);
        assert!(refused.contains(reason), "{claim}: {refused}");
    }
}

#[tokio::test]
async fn only_keys_of_the_purpose_count() {
    let setup = Setup::new();
    for name in ["k02.access-token/main@1", "k19.action-token/main@1"] {
        let stranger = LocalKey::new(name).unwrap();
        let token = stranger.sign(&header(stranger.public()), &setup.claims());
        let request = setup.request(&token.unwrap());
        refusal(setup.verifier.verify(&request).await);
    }
    let mut another_type = header(setup.caller.public());
    another_type.kind = Some("JWT".to_owned());
    let token = setup.caller.sign(&another_type, &setup.claims()).unwrap();
    let refused = refusal(setup.verifier.verify(&setup.request(&token)).await);
    assert!(refused.contains("another type"), "{refused}");
}

#[tokio::test]
async fn a_proof_that_fails_a_check_is_refused() {
    let setup = Setup::new();
    let token = setup.issuer.issue(&setup.claims()).unwrap();
    let other = setup.issuer.issue(&setup.claims()).unwrap();
    let changes: [(&str, Change); 7] = [
        ("not exactly one", &|parts| {
            parts.headers.remove(PROOF);
        }),
        ("not exactly one", &|parts| {
            let proof = parts.headers[PROOF].clone();
            parts.headers.append(PROOF, proof);
        }),
        ("another request", &|parts| parts.method = Method::GET),
        ("another request", &|parts| {
            parts.uri = "https://k18.test/v1/wrap".parse().unwrap();
        }),
        ("another request", &|parts| {
            parts.uri = "https://k13.test/v1/unwrap".parse().unwrap();
        }),
        ("another token", &|parts| {
            let bearer = format!("Bearer {other}").parse().unwrap();
            parts.headers.insert(AUTHORIZATION, bearer);
        }),
        ("not one bearer token", &|parts| {
            let basic = format!("Basic {token}").parse().unwrap();
            parts.headers.insert(AUTHORIZATION, basic);
        }),
    ];
    for (reason, change) in changes {
        let mut parts = setup.request(&token);
        change(&mut parts);
        let refused = refusal(setup.verifier.verify(&parts).await);
        assert!(refused.contains(reason), "{refused}");
    }
}

#[tokio::test]
async fn a_proof_counts_once_and_for_a_minute() {
    let setup = Setup::new();
    let token = setup.issuer.issue(&setup.claims()).unwrap();
    let request = setup.request(&token);
    assert!(setup.verifier.verify(&request).await.unwrap().is_some());
    let refused = refusal(setup.verifier.verify(&request).await);
    assert!(refused.contains("used before"), "{refused}");
    let later = Timestamp::now().after(Duration::from_mins(2));
    let request = setup.request(&token);
    let refused = refusal(setup.verifier.verify_at(&request, later).await);
    assert!(refused.contains("not from now"), "{refused}");
}

#[tokio::test]
async fn a_proof_without_a_place_is_not_accepted() {
    let mut setup = Setup::new();
    setup.verifier = setup.verifier.remembering(1);
    let token = setup.issuer.issue(&setup.claims()).unwrap();
    let first = setup.request(&token);
    assert!(setup.verifier.verify(&first).await.unwrap().is_some());
    for _ in 0..2 {
        let outcome = setup.verifier.verify(&setup.request(&token)).await;
        assert!(matches!(outcome, Err(TokenFault::Overloaded(1))));
    }
    let refused = refusal(setup.verifier.verify(&first).await);
    assert!(refused.contains("used before"), "{refused}");
}

#[tokio::test]
async fn the_host_of_http_1_is_in_its_header() {
    let setup = Setup::new();
    let token = setup.issuer.issue(&setup.claims()).unwrap();
    let mut request = setup.request(&token);
    request.uri = "/v1/unwrap?limit=5".parse().unwrap();
    let refused = refusal(setup.verifier.verify(&request).await);
    assert!(refused.contains("another request"), "{refused}");
    let host = "k18.test".parse().unwrap();
    request.headers.insert(http::header::HOST, host);
    assert!(setup.verifier.verify(&request).await.unwrap().is_some());
}

#[tokio::test]
async fn everything_a_token_names_can_be_revoked() {
    let claims = Setup::new().agent_claims();
    let text = |value: &Value| value.as_str().unwrap().to_owned();
    let cases = [
        // The person signed in 60 seconds before the issue.
        ("principal", PERSON.to_owned(), -30, true),
        ("principal", PERSON.to_owned(), -90, false),
        ("agent", AGENT.to_owned(), 1, true),
        ("agent", AGENT.to_owned(), -1, false),
        ("runtime", text(&claims["act"]["rt"]), 1, true),
        ("delegation", text(&claims["del"]), 1, true),
        ("area", text(&claims["area"]), 1, true),
        ("task_plan", text(&claims["stp"]["pln"]), 1, true),
        ("delegation", Id::generate().to_string(), 1, false),
    ];
    for (kind, id, seconds, is_refused) in cases {
        let setup = Setup::new();
        let mut claims = claims.clone();
        claims["cnf"]["jkt"] = json!(setup.caller.public().thumbprint());
        let issued = Timestamp::now();
        claims["iat"] = json!(issued.time().unix_timestamp());
        let gap = Duration::from_secs(i64::unsigned_abs(seconds));
        let cutoff = if seconds < 0 {
            issued.before(gap)
        } else {
            issued.after(gap)
        };
        setup.issuer.revoke(kind, &id, cutoff);
        let outcome = setup.verify(&claims).await;
        assert_eq!(outcome.is_err(), is_refused, "{kind} {seconds}");
        if is_refused {
            assert!(refusal(outcome).contains("revoked"));
        }
    }
}

/// Neither keys nor a list of cut-offs.
struct Unreachable;

impl TokenKeys for Unreachable {
    fn token_keys(&self) -> Pending<'_, Result<KeySet, Cause>> {
        Box::pin(async { Err("k18 is down".into()) })
    }
}

impl Cutoffs for Unreachable {
    fn revoked_before(&self, _: &str, _: &str) -> Result<Option<Timestamp>, Cause> {
        Err("the list is an hour old".into())
    }
}

#[tokio::test]
async fn without_keys_or_list_nothing_is_decided() {
    let setup = Setup::new();
    let token = setup.issuer.issue(&setup.claims()).unwrap();
    let (keys, cutoffs) = (Arc::clone(&setup.issuer), Arc::clone(&setup.issuer));
    for verifier in [
        Verifier::new(ISSUER, "k18", keys, Arc::new(Unreachable)),
        Verifier::new(ISSUER, "k18", Arc::new(Unreachable), cutoffs),
    ] {
        let outcome = verifier.unwrap().verify(&setup.request(&token)).await;
        assert!(matches!(outcome, Err(TokenFault::Unverifiable(_))));
    }
}
