//! Forged, foreign and expired tokens, and tokens for something else.

use http::{HeaderMap, HeaderValue};
use mycelvion_trust::local_kernel::LocalKeys;
use mycelvion_wire::Timestamp;
use serde_json::{Value, json};

use super::{HEADER, PURPOSE, Token, Tokens, Tool};
use crate::domain::block::{Block, Reason};
use crate::domain::sample::{Sample, asked, header};

fn read(sample: &Sample, headers: &HeaderMap) -> Result<Token, Block> {
    Tokens::new()
        .unwrap()
        .read(headers, &sample.published(PURPOSE))
}

/// Returns what the guardian says about a token with changed claims.
fn check(change: impl FnOnce(&mut Value)) -> Result<(), (Reason, &'static str)> {
    let mut sample = Sample::new();
    change(&mut sample.claims);
    let tool = Tool {
        id: "erp-payments".to_owned(),
        versions: vec!["3.1.9".to_owned(), "3.2.0".to_owned()],
    };
    let token = read(&sample, &sample.headers());
    let checked = token.and_then(|token| token.check(&asked(), &tool, Timestamp::now()));
    checked.map_err(|block| (block.reason, block.check))
}

#[test]
fn a_token_of_k19_for_the_request_is_accepted() {
    assert_eq!(check(|_| ()), Ok(()));
    let sample = Sample::new();
    let token = read(&sample, &sample.headers()).unwrap();
    assert_eq!(token.key, "k19.action-token/post-quantum@1");
    let actors: Vec<_> = token
        .claims
        .actors()
        .map(|actor| actor.subject.as_str())
        .collect();
    assert_eq!(actors, ["a-01h2xcejqtf2nbrexx3vqjhp41"]);
}

#[test]
fn the_last_agent_in_the_chain_sends_or_whoever_the_token_is_for() {
    let (first, last) = (
        "a-01h2xcejqtf2nbrexx3vqjhp41",
        "a-01h2xcejqtf2nbrexx3vqjhp42",
    );
    let person = "p-01h2xcejqtf2nbrexx3vqjhp41";
    for (actors, expected) in [
        (Some(json!({"sub": last, "act": {"sub": first}})), last),
        (Some(json!({"sub": "s-k05", "act": {"sub": first}})), first),
        (Some(json!({"sub": "s-k07"})), person),
        (None, person),
    ] {
        let mut sample = Sample::new();
        let claims = sample.claims.as_object_mut().unwrap();
        claims.insert("sub".to_owned(), json!(person));
        claims.remove("act");
        claims.extend(actors.map(|actors| ("act".to_owned(), actors)));
        let token = read(&sample, &sample.headers()).unwrap();
        assert_eq!(token.claims.sender().as_str(), expected);
    }
}

#[test]
fn what_k19_has_not_signed_is_no_token() {
    let sample = Sample::new();
    let forger = LocalKeys::default();
    forger.renew(PURPOSE, None).unwrap();
    forger.renew("k11.receipt", None).unwrap();
    let kind = "mycelvion-action+jwt";
    let genuine = sample.keys.token(PURPOSE, kind, &sample.claims).unwrap();
    let mut changed = sample.claims.clone();
    changed["target"] = json!("erp:company-02");
    let foreign = sample.keys.token(PURPOSE, kind, &changed).unwrap();
    // The claims of one token with the signature of another one.
    let (_, signature) = genuine.rsplit_once('.').unwrap();
    let (content, _) = foreign.rsplit_once('.').unwrap();
    let mixed = format!("{content}.{signature}");
    for (text, expected) in [
        (String::new(), "malformed"),
        ("a.b.c".to_owned(), "malformed"),
        (mixed, "signature"),
        (
            forger.token(PURPOSE, kind, &sample.claims).unwrap(),
            "signature",
        ),
        (
            forger.token("k11.receipt", kind, &sample.claims).unwrap(),
            "signature",
        ),
        (
            sample
                .keys
                .token(PURPOSE, "at+jwt", &sample.claims)
                .unwrap(),
            "signature",
        ),
    ] {
        let block = read(&sample, &header(HEADER, &text)).unwrap_err();
        assert_eq!(
            (block.reason, block.check),
            (Reason::TokenInvalid, expected),
            "{text:.80}"
        );
    }
}

#[test]
fn a_request_has_exactly_one_token() {
    let sample = Sample::new();
    let missing = read(&sample, &HeaderMap::new()).unwrap_err();
    assert_eq!(missing.check, "missing");
    let mut headers = sample.headers();
    headers.append(HEADER, HeaderValue::from_static("a.b.c"));
    assert_eq!(read(&sample, &headers).unwrap_err().check, "malformed");
}

#[test]
fn a_token_counts_in_its_time_only() {
    let now = Timestamp::now().time().unix_timestamp();
    for (issued, expires, expected) in [
        (now - 200, now - 20, None),
        (now - 211, now - 31, Some("expired")),
        (now + 20, now + 200, None),
        (now + 60, now + 240, Some("early")),
        (now, now + 200, Some("malformed")),
    ] {
        let checked = check(|claims| {
            claims["iat"] = json!(issued);
            claims["exp"] = json!(expires);
        });
        let expected = expected.map_or(Ok(()), |check| Err((Reason::TokenInvalid, check)));
        assert_eq!(checked, expected, "from {issued} to {expires}, now {now}");
    }
}

#[test]
fn a_token_for_something_else_does_not_fit() {
    for (pointer, value, expected) in [
        ("/action", json!("payment.approve"), "action"),
        ("/tool", json!("erp-payments@3.3.0"), "tool"),
        ("/tool", json!("erp-orders@3.2.0"), "tool"),
        ("/tool", json!("erp-payments"), "tool"),
        ("/target", json!("erp:company-02"), "target"),
        ("/stp/tgt", json!("erp:company-02"), "step"),
        ("/area", json!("sales"), "area"),
    ] {
        let checked = check(|claims| *claims.pointer_mut(pointer).unwrap() = value.clone());
        assert_eq!(
            checked,
            Err((Reason::TokenMismatch, expected)),
            "{pointer}: {value}"
        );
    }
    let without_target = check(|claims| {
        claims["stp"].as_object_mut().unwrap().remove("tgt");
    });
    assert_eq!(without_target, Err((Reason::TokenMismatch, "step")));
    let reading = check(|claims| {
        claims.as_object_mut().unwrap().remove("params");
        claims["mode"] = json!("read");
        claims["frame"] = json!({"resources": "erp:*"});
    });
    assert_eq!(reading, Err((Reason::TokenMismatch, "mode")));
}

#[test]
fn a_token_has_the_form_of_its_contract() {
    for (member, value) in [
        ("jti", json!("1")),
        ("epoch", json!(-1)),
        ("mode", json!("all")),
        ("unknown", json!(true)),
        ("params", Value::Null),
    ] {
        let checked = check(|claims| claims[member] = value.clone());
        assert_eq!(
            checked,
            Err((Reason::TokenInvalid, "malformed")),
            "{member}: {value}"
        );
    }
}

#[test]
fn the_correlation_value_is_the_id_of_the_token() {
    let checked = check(|claims| claims["jti"] = json!("019413b1-8a40-7000-8000-000000000002"));
    assert_eq!(checked, Err((Reason::UnsupportedRequest, "header")));
}

#[test]
fn only_a_newer_key_is_a_reason_for_newer_keys() {
    let sample = Sample::new();
    let (old, before) = (sample.headers(), sample.renew());
    let new = sample.headers();
    for (headers, keys, needs_keys) in [
        (&new, &before[PURPOSE], true),
        (&old, &sample.published(PURPOSE), false),
        (&Sample::new().headers(), &before[PURPOSE], false),
    ] {
        let block = Tokens::new().unwrap().read(headers, keys).unwrap_err();
        assert_eq!(block.check, "signature");
        assert_eq!(block.needs_keys, needs_keys, "{block}");
    }
}
