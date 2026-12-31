//! Which rule documents the guardian believes, and which prohibitions it asks about a request.

use mycelvion_jose_pq::{Algorithm, Refusal};
use mycelvion_trust::local_kernel::LocalKeys;
use mycelvion_wire::{Area, Hash, canonical};
use serde_json::{Value, json};

use super::{Book, NoAnswer, PURPOSE, Question, Unfit, Verdict};
use crate::domain::action_type::ActionTypes;
use crate::domain::detect::Detector;
use crate::domain::parameters::Parameters;

/// Version 1 of the prohibition that K11 ships, without its tests.
const SHIPPED: &str = include_str!("../../../tests/shipped-prohibition.json");
/// The hash of this version in K11.
const HASH: &str = "sha256:2f0b39082e6555d390b403415b8ca3119041f69a6d94f23cc4596b70b1df092d";
const NUMBER: &str = "DE89 3704 0044 0532 0130 00";

/// Signs rule documents like K11.
struct Signer(LocalKeys);

impl Signer {
    fn new() -> Self {
        let keys = LocalKeys::default();
        keys.renew(PURPOSE, Some(Algorithm::EdDsa)).unwrap();
        Self(keys)
    }

    /// Returns the first version of a rule document that is in force.
    fn document(&self, content: &Value) -> Value {
        let hash = Hash::sha256(&canonical(content).unwrap());
        let area = content["area"].as_str().unwrap_or_default();
        let signed = json!({"area": area, "hash": hash, "id": content["id"], "version": 1});
        let signature = self.0.sign(PURPOSE, &canonical(&signed).unwrap());
        json!({
            "content": content, "version": 1, "state": "active", "hash": hash,
            "signature": signature.unwrap().detach(),
        })
    }

    /// Returns the shipped prohibition as K11 gives it out.
    fn shipped(&self) -> Value {
        self.document(&serde_json::from_str(SHIPPED).unwrap())
    }

    /// Puts prohibitions in force, the shipped one first.
    fn in_force(&self, contents: &[Value]) -> Book {
        let mut documents = vec![self.shipped()];
        documents.extend(contents.iter().map(|content| self.document(content)));
        self.book(documents).unwrap()
    }

    /// Takes over a list of documents.
    fn book(&self, documents: Vec<Value>) -> Result<Book, Unfit> {
        let keys = self.0.published(PURPOSE).unwrap().unwrap();
        let documents = serde_json::from_value(Value::Array(documents));
        Book::new(documents.unwrap(), &keys)
    }
}

/// Returns the content of a prohibition for every action.
fn prohibition(id: &str, rule: &str) -> Value {
    json!({
        "id": id, "tier": "default", "type": "prohibition", "title": "A rule of a test",
        "reason_code": "test", "owner": "test", "action_types": ["*"],
        "rego": format!("package rule\n{rule}\n"),
    })
}

/// Returns the parameters for the start of a workflow.
fn start() -> Value {
    json!({"definition": "leave@1.0.0", "inputs": {}})
}

/// Asks about an action, with what the detectors find in its parameters.
fn ask(book: &Book, area: &str, action: &str, parameters: Value) -> Verdict {
    let types = ActionTypes::new([].into()).unwrap();
    let action = types.find(action).unwrap();
    let parameters = Parameters::new(serde_json::from_value(parameters).unwrap()).unwrap();
    let detector = Detector::new(["example.org".to_owned()]);
    let facts = detector.facts(&action.content(&parameters).unwrap());
    let question = Question {
        action: &action.name,
        mode: action.mode,
        target: "graph:mailbox/self",
        parameters: parameters.values(),
        facts: &facts,
    };
    book.ask(&Area::parse(area).unwrap(), &question).unwrap()
}

/// Returns the verdict that only these rules speak.
fn spoken(names: &[&str]) -> Verdict {
    Verdict {
        spoken: names.iter().map(|name| (*name).to_owned()).collect(),
        unanswered: Vec::new(),
    }
}

#[test]
fn no_account_number_leaves_in_a_text() {
    let signer = Signer::new();
    let shipped = signer.shipped();
    assert_eq!(shipped["hash"], HASH);
    let book = signer.book(vec![shipped]).unwrap();
    let mail = |to: &str, body: &str| {
        let mail = json!({"to": [to], "subject": "s", "body": body, "body_type": "text"});
        ask(&book, "default", "mail.send", mail)
    };
    let prohibited = spoken(&["baseline.text.account-number@1"]);
    assert_eq!(mail("ada@example.com", NUMBER), prohibited);
    assert_eq!(mail("ada@example.com", "Hello"), spoken(&[]));
    assert_eq!(mail("ada@example.org", NUMBER), spoken(&[]));
    // The rule is not about payments, whatever stands in them.
    let payment = json!({
        "invoice": "1", "amount_cents": 1, "currency": "EUR", "creditor": "K-1",
        "reference": NUMBER,
    });
    let paid = ask(&book, "default", "payment.create", payment);
    assert_eq!(paid, spoken(&[]));
}

#[test]
fn a_prohibition_of_an_area_applies_only_there() {
    let signer = Signer::new();
    let mut legal = prohibition("legal.no-start", "deny := true");
    legal["area"] = json!("legal");
    let everywhere = prohibition("default.no-start", "deny := true");
    let book = signer.in_force(&[legal, everywhere]);
    let start = |area| ask(&book, area, "workflow.start", start());
    assert_eq!(start("default"), spoken(&["default.no-start@1"]));
    let both = spoken(&["legal.no-start@1", "default.no-start@1"]);
    assert_eq!(start("legal"), both);
}

#[test]
fn a_rule_without_an_answer_silences_no_other() {
    let signer = Signer::new();
    let rules = [
        ("a.unreadable", "allow := true"),
        ("b.failing", "deny if to_number(input.target) > 1"),
        ("c.speaking", "deny if input.mode == \"write\""),
    ];
    let book = signer.in_force(&rules.map(|(id, rule)| prohibition(id, rule)));
    let verdict = ask(&book, "default", "workflow.start", start());
    assert_eq!(verdict.spoken, ["c.speaking@1"]);
    let [(first, unreadable), (second, failed)] = &verdict.unanswered[..] else {
        panic!("{verdict:?}");
    };
    assert_eq!([first, second], ["a.unreadable@1", "b.failing@1"]);
    assert!(matches!(unreadable, NoAnswer::Unreadable(_)));
    assert_eq!(*failed, NoAnswer::Failed(Some(2)));
}

#[test]
fn what_k11_has_not_signed_is_not_believed() {
    let signer = Signer::new();
    let name = "baseline.text.account-number@1".to_owned();
    let shipped = signer.shipped();
    let refused = |member: &str, value: Value| {
        let mut changed = shipped.clone();
        *changed.pointer_mut(member).unwrap() = value;
        signer.book(vec![changed]).err()
    };
    let other = Some(Unfit::Content(name.clone()));
    assert_eq!(refused("/content/rego", json!("package rule")), other);
    assert_eq!(refused("/content/type", json!("condition")), other);
    assert_eq!(refused("/hash", json!(Hash::sha256(b"other"))), other);
    let signature = |refusal| Some(Unfit::Signature(name.clone(), refusal));
    let none = signature(Refusal::Unexpected("no signature"));
    assert_eq!(refused("/signature", Value::Null), none);
    let foreign = Signer::new().shipped()["signature"].clone();
    let foreign = refused("/signature", foreign);
    assert_eq!(foreign, signature(Refusal::Signature));
    let second = Unfit::Signature(name.replace("@1", "@2"), Refusal::Signature);
    assert_eq!(refused("/version", json!(2)), Some(second));
    let retired = Some(Unfit::NotInForce(name.clone()));
    assert_eq!(refused("/state", json!("superseded")), retired);
}

#[test]
fn a_list_that_cannot_be_complete_is_not_believed() {
    let signer = Signer::new();
    let refused = |documents| signer.book(documents).err();
    assert_eq!(refused(vec![]), Some(Unfit::NoBaseline));
    let own = signer.document(&prohibition("default.own", "deny := false"));
    assert_eq!(refused(vec![own]), Some(Unfit::NoBaseline));
    let twice = Unfit::Repeated("baseline.text.account-number@1".to_owned());
    let twice = Some(twice);
    assert_eq!(refused(vec![signer.shipped(), signer.shipped()]), twice);
    // A condition is not asked here. When its signature is wrong, somebody has changed the list.
    let mut condition = prohibition("default.other", "deny := true");
    condition["type"] = json!("condition");
    let book = signer.in_force(std::slice::from_ref(&condition));
    let verdict = ask(&book, "default", "workflow.start", start());
    assert_eq!(verdict, spoken(&[]));
    let mut changed = signer.document(&condition);
    changed["version"] = json!(2);
    let changed = refused(vec![signer.shipped(), changed]);
    assert!(matches!(changed, Some(Unfit::Signature(..))), "{changed:?}");
}
