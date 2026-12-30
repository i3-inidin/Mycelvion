//! Forged and foreign receipts, and receipts for something else.

use http::{HeaderMap, HeaderName};
use mycelvion_jose_pq::Algorithm;
use mycelvion_trust::local_kernel::LocalKeys;
use serde_json::{Value, json};

use super::{HEADER, PURPOSE, Receipt, Receipts};
use crate::domain::block::{Block, Reason};
use crate::domain::sample::{Sample, asked, encoded, header};
use crate::domain::token::{self, Token, Tokens};

const OTHER_HASH: &str = "sha256:0000000000000000000000000000000000000000000000000000000000000000";

fn read(sample: &Sample, headers: &HeaderMap) -> Result<Receipt, Block> {
    Receipts::new()
        .unwrap()
        .read(headers, &sample.published(PURPOSE))
}

fn token(sample: &Sample) -> Token {
    let keys = sample.published(token::PURPOSE);
    Tokens::new()
        .unwrap()
        .read(&sample.headers(), &keys)
        .unwrap()
}

/// Returns what the guardian says when a member of the receipt or the claims has another value.
fn check(change: impl FnOnce(&mut Sample)) -> Result<(), (Reason, &'static str)> {
    let mut sample = Sample::new();
    change(&mut sample);
    let (asked, token) = (asked(), token(&sample));
    let checked = read(&sample, &sample.headers()).and_then(|receipt| {
        receipt.check(&asked, &token)?;
        receipt.check_contents(&asked, &token)
    });
    checked.map_err(|block| (block.reason, block.check))
}

#[test]
fn the_receipt_for_the_token_and_the_request_is_accepted() {
    assert_eq!(check(|_| ()), Ok(()));
    let without = check(|sample| {
        sample.receipt.as_object_mut().unwrap().remove("params");
    });
    assert_eq!(without, Ok(()));
}

#[test]
fn a_receipt_for_something_else_does_not_fit() {
    for (member, value, expected) in [
        (
            "token",
            json!("019413b1-8a40-7000-8000-000000000002"),
            "token",
        ),
        ("action", json!("payment.approve"), "action"),
        ("target", json!("erp:company-02"), "target"),
        ("content_hash", json!("none"), "malformed"),
        ("unknown", json!(true), "malformed"),
    ] {
        let checked = check(|sample| sample.receipt[member] = value.clone());
        assert_eq!(
            checked,
            Err((Reason::ReceiptInvalid, expected)),
            "{member}: {value}"
        );
    }
}

#[test]
fn what_arrives_is_what_was_decided() {
    let content = check(|sample| sample.receipt["content_hash"] = json!(OTHER_HASH));
    assert_eq!(content, Err((Reason::ContentMismatch, "content")));
    let receipt = check(|sample| sample.receipt["params"] = json!(OTHER_HASH));
    assert_eq!(receipt, Err((Reason::ContentMismatch, "params")));
    let claims = check(|sample| sample.claims["params"] = json!(OTHER_HASH));
    assert_eq!(claims, Err((Reason::ContentMismatch, "params")));
}

#[test]
fn a_receipt_has_both_signatures_of_k11() {
    let sample = Sample::new();
    let stranger = LocalKeys::default();
    stranger.renew(PURPOSE, Some(Algorithm::Es256)).unwrap();
    let text = sample.receipt.to_string();
    let genuine = json!(sample.keys.sign(PURPOSE, text.as_bytes()).unwrap());
    let forged = json!(stranger.sign(PURPOSE, text.as_bytes()).unwrap());
    let signatures = |first: &Value, second: &Value| {
        let mut set = genuine.clone();
        set["signatures"] = json!([first["signatures"][0], second["signatures"][1]]);
        encoded(&set)
    };
    let mut detached = genuine.clone();
    detached.as_object_mut().unwrap().remove("payload");
    let mut single = genuine.clone();
    single["signatures"].as_array_mut().unwrap().pop();
    assert!(read(&sample, &header(HEADER, &signatures(&genuine, &genuine))).is_ok());
    for (text, expected) in [
        (signatures(&forged, &genuine), "signature"),
        (signatures(&genuine, &forged), "signature"),
        (encoded(&single), "signature"),
        (encoded(&detached), "malformed"),
        (genuine.to_string(), "malformed"),
        ("e30".to_owned(), "malformed"),
    ] {
        let block = read(&sample, &header(HEADER, &text)).unwrap_err();
        assert_eq!(
            (block.reason, block.check),
            (Reason::ReceiptInvalid, expected),
            "{text:.60}"
        );
    }
    let without = read(&sample, &header(HeaderName::from_static("x-other"), "1"));
    assert_eq!(without.unwrap_err().check, "missing");
}
