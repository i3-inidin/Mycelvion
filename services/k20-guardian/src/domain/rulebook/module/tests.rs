//! What rules answer: the cases of the corpus, and everything that is no answer.

use std::thread;
use std::time::{Duration, Instant};

use serde::Deserialize;
use serde_json::{Map, Value, json};

use super::{Input, Module, NoAnswer, Question};
use crate::domain::action_type::Access;
use crate::domain::detect::{Content, Detector};

/// The cases that the evaluators of K11 and of the guardians both have to pass.
const CORPUS: &str = include_str!("../../../../tests/corpus/generated/k11.rule-corpus.v1.json");
/// The contract that lists the functions a module may call.
const RULEBOOK: &str = include_str!("../../../../tests/corpus/generated/k11.rulebook.v1.json");

#[derive(Deserialize)]
struct Corpus {
    content: Cases,
}

#[derive(Deserialize)]
struct Cases {
    cases: Vec<Case>,
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Case {
    name: String,
    rule: String,
    #[serde(default)]
    speaks: Vec<Value>,
    #[serde(default)]
    silent: Vec<Value>,
    #[serde(default)]
    fails: Vec<Value>,
}

impl Case {
    /// Returns every answer that is another one than expected.
    fn wrong(&self) -> Vec<String> {
        let module = match read(&self.rule) {
            Ok(module) => module,
            Err(cause) => return vec![format!("{}: {cause}", self.name)],
        };
        let speaks = self.speaks.iter().map(|each| (Some(true), each));
        let silent = self.silent.iter().map(|each| (Some(false), each));
        let fails = self.fails.iter().map(|each| (None, each));
        let mut wrong = Vec::new();
        for (expected, parameters) in speaks.chain(silent).chain(fails) {
            let answer = ask(&module, parameters);
            if answer.as_ref().ok() != expected.as_ref() {
                wrong.push(format!("{}, {parameters}: {answer:?}", self.name));
            }
        }
        wrong
    }
}

fn corpus() -> Vec<Case> {
    let corpus: Corpus = serde_json::from_str(CORPUS).unwrap();
    corpus.content.cases
}

/// Reads a rule without its first line.
fn read(rule: &str) -> Result<Module, NoAnswer> {
    Module::read(&format!("package rule\n\n{rule}\n"))
}

/// Asks a rule about a mail with these parameters.
fn ask(module: &Module, parameters: &Value) -> Result<bool, NoAnswer> {
    let none = Map::new();
    let question = Question {
        action: "mail.send",
        mode: Access::Write,
        target: "graph:mailbox/self",
        parameters: parameters.as_object().unwrap_or(&none),
        facts: &Detector::new([]).facts(&Content::default()),
    };
    module.speaks(&Input::new(&question)?)
}

#[test]
fn the_answers_are_those_of_the_corpus() {
    let wrong: Vec<_> = corpus().iter().flat_map(Case::wrong).collect();
    assert!(wrong.is_empty(), "{wrong:#?}");
}

#[test]
fn the_corpus_calls_every_function_of_the_contract() {
    let rulebook: Value = serde_json::from_str(RULEBOOK).unwrap();
    let rego = &rulebook["schemas"]["$defs"]["k11-rulebook.RuleContent"]["properties"]["rego"];
    let functions = rego["x-mycelvion-functions"].as_array().unwrap();
    assert!(functions.len() > 40, "{functions:?}");
    let cases = corpus();
    for function in functions {
        let call = format!("{}(", function.as_str().unwrap());
        let called = cases.iter().any(|case| case.rule.contains(&call));
        assert!(called, "no case calls {call}…)");
    }
}

#[test]
fn a_rule_sees_the_whole_request() {
    let rule = r#"deny if {
        input.action == "mail.send"
        input.mode == "write"
        input.target == "graph:mailbox/self"
        input.facts.recipients.count == 0
        count(object.keys(input)) == 5
    }"#;
    let module = read(rule).unwrap();
    assert_eq!(ask(&module, &json!({})), Ok(true));
}

#[test]
fn what_is_no_prohibition_is_not_read() {
    for text in [
        "",
        "package rule",
        "package other\n\ndeny if input.mode == \"write\"",
        "package rule\n\nrefer if input.mode == \"write\"",
        "package rule\n\ndeny everything",
        "package rule\n\ndeny if unknown > 1",
    ] {
        let read = Module::read(text).err();
        assert!(
            matches!(read, Some(NoAnswer::Unreadable(_))),
            "{text:?}: {read:?}"
        );
    }
}

// A rule that has no answer must never look like one that is silent.
#[test]
fn no_answer_is_not_silence() {
    for (rule, expected) in [
        ("deny := \"no\"", NoAnswer::NoDecision),
        ("deny := input.parameters", NoAnswer::NoDecision),
        (
            "deny if to_number(input.action) > 1",
            NoAnswer::Failed(Some(3)),
        ),
        // The evaluator has no function that reaches the network.
        ("deny if http.send({})", NoAnswer::Failed(Some(3))),
    ] {
        assert_eq!(
            ask(&read(rule).unwrap(), &json!({})),
            Err(expected),
            "{rule}"
        );
    }
}

#[test]
fn an_error_names_the_line_and_no_value() {
    let rule = r#"deny if {
        input.mode == "write"
        to_number(input.parameters.text) > 1
    }"#;
    let module = read(rule).unwrap();
    let failed = ask(&module, &json!({"text": "confidential"})).unwrap_err();
    assert_eq!(failed.to_string(), "the module fails in line 5");
}

#[test]
fn a_module_that_takes_too_long_is_stopped() {
    let rule = "deny if {
        some a in input.parameters.list
        some b in input.parameters.list
        some c in input.parameters.list
        some d in input.parameters.list
        a + b + c + d == 0
    }";
    let module = read(rule).unwrap();
    let begun = Instant::now();
    let answer = ask(&module, &json!({"list": vec![1; 1000]}));
    assert_eq!(answer, Err(NoAnswer::TooLong));
    assert!(begun.elapsed() < Duration::from_secs(5));
}

#[test]
fn many_requests_ask_a_rule_at_the_same_time() {
    let module = read("deny if input.parameters.number > 1").unwrap();
    thread::scope(|scope| {
        for number in 0..4 {
            let module = &module;
            scope.spawn(move || {
                assert_eq!(ask(module, &json!({"number": number})), Ok(number > 1));
            });
        }
    });
}
