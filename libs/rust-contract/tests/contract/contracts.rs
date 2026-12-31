//! Which operation a request is for, who may call it, and what matches the contract.

use std::collections::HashMap;

use http::{HeaderMap, Method, StatusCode};
use mycelvion_contract::{Callers, Contract, Operation, query};
use serde_json::{Value, json};

const JSON: Option<&str> = Some("application/json; charset=utf-8");
const EVIDENCE: &[u8] = include_bytes!("generated/k13.evidence.v1.json");
const HALT: &[u8] = include_bytes!("generated/k14.halt.v1.json");
const TOKEN: &[u8] = include_bytes!("generated/k02.access-token.v1.json");

/// Loads a contract with one operation that is described by the test.
fn sample(consumers: &Value, change: impl FnOnce(&mut Value)) -> Contract {
    let mut operation = json!({
        "id": "sample", "method": "GET", "path": "/v1/things/{id}", "security": [["mtls"]],
        "parameters": [
            {"name": "id", "in": "path", "required": true, "schema": "text"},
            {"name": "limit", "in": "query", "required": false, "schema": "number"},
            {"name": "kind", "in": "query", "required": false, "schema": "list"},
            {"name": "deep", "in": "query", "required": false, "schema": "flag"},
            {"name": "Idempotency-Key", "in": "header", "required": true, "schema": "text"}],
        "request": null, "responses": {"204": {}}});
    change(&mut operation);
    let contract = json!({
        "contract": "k09.sample.v1", "version": "1.0.0", "consumers": consumers,
        "operations": [operation],
        "schemas": {"$schema": "https://json-schema.org/draft/2020-12/schema", "$defs": {
            "text": {"type": "string", "pattern": "^[a-z/]+$"},
            "number": {"type": "integer", "maximum": 10},
            "flag": {"type": "boolean"},
            "list": {"type": "array", "items": {"enum": ["p", "q"]}},
            "either": {"oneOf": [
                {"type": "object", "required": ["a"], "additionalProperties": false,
                 "properties": {"a": {"type": "integer"}}},
                {"type": "object", "required": ["b"], "additionalProperties": false,
                 "properties": {"b": {"type": "string", "format": "date-time"}}}]}}}});
    Contract::load(contract.to_string().as_bytes()).unwrap()
}

fn first(contract: &Contract) -> &Operation {
    contract.operations().first().unwrap()
}

#[test]
fn a_request_leads_to_its_operation() {
    let evidence = Contract::load(EVIDENCE).unwrap();
    assert_eq!(evidence.name(), "k13.evidence.v1");
    assert_eq!(evidence.component(), "k13");
    for operation in evidence.operations() {
        assert_ne!(operation.callers(), Callers::External, "{}", operation.id());
        assert!(evidence.operation(operation.id()).is_some());
    }
    let find = |method: Method, path: &str| {
        let found = evidence.find(&method, path);
        found.map(|(operation, values)| (operation.id().to_owned(), values))
    };
    assert_eq!(
        find(Method::POST, "/v1/entries").unwrap().0,
        "writeEntry",
        "a path without parameters"
    );
    assert!(
        find(Method::DELETE, "/v1/entries").is_none(),
        "nothing is deleted"
    );
    assert!(find(Method::GET, "/v1/unknown").is_none());
}

#[test]
fn a_path_parameter_may_contain_a_slash() {
    let contract = sample(&json!(["all"]), |_| {});
    let path = "/v1/things/k13.person%2Fp-1";
    let (operation, values) = contract.find(&Method::GET, path).unwrap();
    assert_eq!(values["id"], "k13.person/p-1");
    let address = operation.address(
        &[("id", "k13.person/p-1")],
        &[("limit", "3"), ("kind", "p q")],
    );
    assert_eq!(address.unwrap(), format!("{path}?limit=3&kind=p%20q"));
    assert!(
        operation.address(&[], &[]).is_err(),
        "the parameter is missing"
    );
    for path in ["/v1/things/", "/v1/things/%zz", "/v1/things/a/b"] {
        assert!(contract.find(&Method::GET, path).is_none(), "{path}");
    }
}

#[test]
fn only_consumers_may_call() {
    let of_contract = sample(&json!(["k01", "k09-connectors"]), |_| {});
    for (workload, is_allowed) in [
        ("k01", true),
        ("k01-web", true),
        ("k01-front", false),
        ("k01-voice", false),
        ("k01-voice-sip", false),
        ("k09-connector-graph", true),
        ("k09", false),
        ("k09-connectorgraph", false),
        ("k02", false),
        ("", false),
    ] {
        assert_eq!(
            first(&of_contract).allows(workload),
            is_allowed,
            "{workload}"
        );
    }
    let outward = sample(&json!(["k01-front", "k01-voices"]), |_| {});
    for (workload, is_allowed) in [
        ("k01-front", true),
        ("k01-voice-sip", true),
        ("k01-voice", false),
        ("k01", false),
    ] {
        assert_eq!(first(&outward).allows(workload), is_allowed, "{workload}");
    }
    let own = sample(&json!(["k01"]), |operation| {
        operation["consumers"] = json!(["k17"]);
    });
    assert!(first(&own).allows("k17") && !first(&own).allows("k01"));
    let all = sample(&json!(["all"]), |_| {});
    assert!(first(&all).allows("k17"));
}

#[test]
fn the_security_of_an_operation_names_its_callers() {
    for (security, callers) in [
        (json!([]), Callers::Anonymous),
        (json!([["mtls"]]), Callers::Component),
        (json!([["accessToken", "mtls"]]), Callers::PersonOrAgent),
        (
            json!([["mtls"], ["accessToken", "mtls"]]),
            Callers::ComponentOrPerson,
        ),
        (json!([["session"]]), Callers::External),
        (json!([["mtls"], []]), Callers::External),
    ] {
        let contract = sample(&json!([]), |operation| operation["security"] = security);
        assert_eq!(first(&contract).callers(), callers);
    }
}

#[test]
fn parameters_are_read_in_their_type() {
    let contract = sample(&json!([]), |_| {});
    let operation = first(&contract);
    let path = |id: &str| HashMap::from([("id".to_owned(), id.to_owned())]);
    let mut headers = HeaderMap::new();
    headers.insert("idempotency-key", "abc".parse().unwrap());
    for (text, is_valid) in [
        ("", true),
        ("limit=10&kind=p&kind=q&deep=true", true),
        ("kind=q", true),
        ("unknown=1", true),
        ("limit=11", false),
        ("limit=ten", false),
        ("kind=r", false),
        ("limit=1&limit=2", false),
        ("limit=1%20OR%201%3D1", false),
        ("deep=yes", false),
    ] {
        let outcome = operation.check_parameters(&path("abc"), &query(text).unwrap(), &headers);
        assert_eq!(outcome.is_ok(), is_valid, "{text}");
    }
    let refused = |path, headers| {
        operation
            .check_parameters(&path, &[], &headers)
            .unwrap_err()
    };
    let fault = refused(path("ABC"), headers.clone());
    assert_eq!(fault.to_string(), "path does not match the contract: id");
    let fault = refused(path("abc"), HeaderMap::new());
    let expected = "header does not match the contract: Idempotency-Key is missing";
    assert_eq!(fault.to_string(), expected);
}

#[test]
fn faults_name_fields_and_never_values() {
    let evidence = Contract::load(EVIDENCE).unwrap();
    let write = evidence.operation("writeEntry").unwrap();
    for body in [
        "{}",
        r#"{"type": 7, "extra": "Alice"}"#,
        r#"{"type": "a.b.v1", "type": "c.d.v1"}"#,
        r#"{"type""#,
        "[]",
    ] {
        let fault = write.check_request(JSON, body.as_bytes()).unwrap_err();
        assert!(!fault.to_string().contains("Alice"), "{fault}");
    }
    assert!(write.check_request(Some("text/plain"), b"x").is_err());
    assert!(
        write.check_request(None, b"").is_err(),
        "the body is missing"
    );

    let request = json!({"required": false, "content": {"application/json": "either"}});
    let contract = sample(&json!([]), |operation| operation["request"] = request);
    let check = |body: &str| first(&contract).check_request(JSON, body.as_bytes());
    assert_eq!(check(""), Ok(()));
    assert_eq!(check(r#"{"a": 1}"#), Ok(()));
    assert_eq!(check(r#"{"b": "2026-12-30T10:00:00.000Z"}"#), Ok(()));
    let fault = check(r#"{"b": "Alice"}"#).unwrap_err().to_string();
    assert!(
        fault.contains("/ lacks a") && fault.contains("/b"),
        "{fault}"
    );
    assert!(fault.contains("/ has unknown fields"), "{fault}");
}

#[test]
fn answers_outside_the_contract_are_faults() {
    let evidence = Contract::load(EVIDENCE).unwrap();
    let write = evidence.operation("writeEntry").unwrap();
    let check = |status: u16, content_type: &str, body: &str| {
        let status = StatusCode::from_u16(status).unwrap();
        write.check_response(status, Some(content_type), body.as_bytes())
    };
    assert!(check(418, "application/json", "{}").is_err());
    assert!(check(201, "application/json", r#"{"sequence": "x"}"#).is_err());
    assert!(check(201, "application/json", "").is_err());
    assert!(check(501, "application/problem+json", "{}").is_ok());
    assert!(check(200, "application/problem+json", "{}").is_err());

    let contract = sample(&json!([]), |_| {});
    let empty = |body| first(&contract).check_response(StatusCode::NO_CONTENT, None, body);
    assert!(empty(b"").is_ok() && empty(b"{}").is_err());
}

#[test]
fn a_stream_carries_only_the_events_of_the_contract() {
    let halt = Contract::load(HALT).unwrap();
    let stream = halt.operation("streamState").unwrap();
    let is_stream = |content_type| {
        stream
            .check_stream(StatusCode::OK, Some(content_type))
            .is_ok()
    };
    assert!(is_stream("text/event-stream; charset=utf-8") && !is_stream("application/json"));
    let state = br#"{"version":7,"issued":"2026-12-30T10:00:00.000Z","halts":[]}"#;
    assert!(stream.has_event("state") && !stream.has_event("states"));
    assert_eq!(stream.check_event("state", state), Ok(()));
    assert!(stream.check_event("state", br#"{"version":7}"#).is_err());
    assert!(stream.check_event("states", state).is_err());
}

#[test]
fn a_document_is_checked_as_a_whole() {
    let token = Contract::load(TOKEN).unwrap();
    assert!(token.check_document(b"{}").is_err());
    let evidence = Contract::load(EVIDENCE).unwrap();
    assert!(
        evidence.check_document(b"{}").is_err(),
        "it describes no document"
    );
}

#[test]
fn a_broken_contract_is_not_loaded() {
    let broken = |change: &dyn Fn(&mut Value)| {
        let mut contract = json!({
            "contract": "k09.sample.v1", "version": "1.0.0", "schemas": {"$defs": {}},
            "operations": [{"id": "x", "method": "GET", "path": "/x", "security": [],
                "request": null, "responses": {}}]});
        change(&mut contract);
        Contract::load(contract.to_string().as_bytes()).err()
    };
    assert!(broken(&|_| {}).is_none());
    let unknown = json!([{"name": "a", "in": "query", "required": false, "schema": "missing"}]);
    let changes: [&dyn Fn(&mut Value); 4] = [
        &|contract| contract["operations"][0]["parameters"] = unknown.clone(),
        &|contract| contract["operations"][0]["method"] = json!("GET IT"),
        &|contract| contract["operations"][0]["security"] = Value::Null,
        &|contract| contract["operations"] = json!("none"),
    ];
    for change in changes {
        assert!(broken(change).is_some());
    }
}
