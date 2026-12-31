//! What the detectors get to see of the parameters of an action.

use serde_json::{Value, json};

use super::ActionTypes;
use crate::domain::detect::Content;
use crate::domain::parameters::Parameters;

/// Returns the content of an action of the product.
fn content(action: &str, parameters: Value) -> Content {
    let values = serde_json::from_value(parameters).unwrap();
    let parameters = Parameters::new(values).unwrap();
    let types = ActionTypes::new([].into()).unwrap();
    types.find(action).unwrap().content(&parameters).unwrap()
}

#[test]
fn a_mail_has_its_subject_before_its_body_and_every_address_once() {
    let mail = json!({
        "to": ["Ada@example.org", "bob@example.com"], "cc": ["ada@Example.org"],
        "body": "second", "body_type": "text", "subject": "first",
    });
    let Content { recipients, texts } = content("mail.send", mail);
    assert_eq!(texts, ["first", "second"]);
    let recipients: Vec<_> = recipients.into_iter().collect();
    assert_eq!(recipients, ["ada@example.org", "bob@example.com"]);
}

#[test]
fn what_the_agent_has_named_itself_is_a_text() {
    let start = json!({
        "definition": "leave@1.0.0", "note": "last",
        "inputs": {"\u{e000}": true, "\u{10000}": null, "to": [1.50, 1e21], "a": {"b": "c"}},
    });
    // The order of RFC 8785, in which signs count by their units in UTF-16.
    let expected = "a b c to 1.5 1e+21 \u{10000} \u{e000} last";
    assert_eq!(content("workflow.start", start).texts.join(" "), expected);
}

#[test]
fn a_type_without_content_has_none() {
    let Content { recipients, texts } = content("payment.approve", json!({"payment": "P-1"}));
    assert_eq!((recipients.len(), texts.len()), (0, 0));
}
