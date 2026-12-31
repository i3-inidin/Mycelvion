//! Which paths a route takes, and which descriptions contradict themselves.

use http::Method;
use serde_json::{Value, json};

use super::{Description, Found, Routes, Target};
use crate::domain::action_type::ActionTypes;

/// A package of the customer with a type that has all forms of parameters.
fn types() -> ActionTypes {
    let packages = json!({"hr.leave-request": {"mode": "write", "parameters": {
    "type": "object", "additionalProperties": false, "required": ["person", "year", "days"],
    "properties": {
        "person": {"type": "string"}, "year": {"type": "integer"}, "days": {"type": "number"},
        "note": {"type": "string"},
    }}}});
    ActionTypes::new(serde_json::from_value(packages).unwrap()).unwrap()
}

fn routes(described: Value) -> Result<Routes, String> {
    let targets = json!([
        {"name": "hr:company-01", "resource": "company 01"},
        {"name": "hr:leave/self", "resource": "self"},
    ]);
    let targets: Vec<Target> = serde_json::from_value(targets).unwrap();
    let described: Vec<Description> = serde_json::from_value(described).unwrap();
    Routes::new(&described, &types(), targets).map_err(|error| error.to_string())
}

/// Returns target and parameters of a path of the only route.
fn read(path: &str) -> Option<(String, Value)> {
    let routes = routes(json!([{
        "action": "hr.leave-request", "method": "PUT", "path": "/{$target}/leave/{person}/{year}",
    }]));
    let Found { target, values, .. } = routes.unwrap().find(&Method::PUT, path)?;
    Some((target.name.clone(), values.into()))
}

#[test]
fn a_path_names_target_and_parameters() {
    let expected = json!({"person": "Müller", "year": 2027});
    let expected = Some(("hr:company-01".to_owned(), expected));
    assert_eq!(read("/company%2001/leave/M%C3%BCller/2027"), expected);
}

#[test]
fn a_value_has_one_spelling_and_leads_nowhere_else() {
    for path in [
        "/company%2001/leave/M%c3%bcller/2027",
        "/company%2001/leave/%4Duller/2027",
        "/company%2001/leave/a+b/2027",
        "/company%2001/leave/a%2Fb/2027",
        "/company%2001/leave/a%5Cb/2027",
        "/company%2001/leave/a%00b/2027",
        "/company%2001/leave/a%252Fb/2027",
        "/company%2001/leave/..%3B/2027",
        "/company%2001/leave/.%3Bb/2027",
        "/company%2001/leave/a%3Bb/2027",
        "/company%2001/leave/a;b/2027",
        "/company%2001/leave/7%3F/2027",
        "/company%2001/leave/7%23/2027",
        "/company%2001/leave/%3F/2027",
        "/company%2001/leave/a%23b/2027",
        "/company%2001/leave/../2027",
        "/company%2001/leave/%2E%2E/2027",
        "/company%2001/leave/./2027",
        "/company%2001/leave//2027",
        "/company%2001/leave/%FF/2027",
        "/company%2001/leave/a/02027",
        "/company%2001/leave/a/+2027",
        "/company%2001/leave/a/-0",
        "/company%2001/leave/a/9007199254740992",
        "/company%2001/leave/a/two",
        "/company%2001/leave/a/2027/",
        "//company%2001/leave/a/2027",
        "/company%2001/LEAVE/a/2027",
        "/company%2003/leave/a/2027",
        "company%2001/leave/a/2027",
    ] {
        assert_eq!(read(path), None, "{path}");
    }
}

#[test]
fn another_method_is_another_request() {
    let route = json!([{"action": "hr.leave-request", "method": "POST", "path": "/leave",
        "target": "hr:leave/self"}]);
    let routes = routes(route).unwrap();
    assert!(routes.find(&Method::POST, "/leave").is_some());
    assert!(routes.find(&Method::PUT, "/leave").is_none());
}

#[test]
fn a_description_that_contradicts_itself_is_refused() {
    let route = |action: &str, path: &str, target: Value| json!({"action": action, "method": "PUT", "path": path, "target": target});
    let (leave, own) = ("hr.leave-request", json!("hr:leave/self"));
    let none = Value::Null;
    let cases = [
        (
            "nobody knows hr.other",
            json!([route("hr.other", "/a", own.clone())]),
        ),
        ("name the target", json!([route(leave, "/a", none.clone())])),
        (
            "name the target",
            json!([route(leave, "/{$target}", own.clone())]),
        ),
        (
            "not among",
            json!([route(leave, "/a", json!("hr:company-02"))]),
        ),
        (
            "twice",
            json!([route(leave, "/{person}/{person}", own.clone())]),
        ),
        (
            "twice",
            json!([route(leave, "/{$target}/{$target}", none.clone())]),
        ),
        (
            "its place note is no text",
            json!([{"action": leave, "method": "PUT", "path": "/a", "target": own,
                "place": "note"}]),
        ),
        (
            "its place year is no text",
            json!([{"action": leave, "method": "PUT", "path": "/a", "target": own,
                "place": "year"}]),
        ),
        // One is no text and no whole number, one can be missing, and nobody knows the last one.
        (
            "days is no parameter",
            json!([route(leave, "/{days}", own.clone())]),
        ),
        (
            "note is no parameter",
            json!([route(leave, "/{note}", own.clone())]),
        ),
        (
            "name is no parameter",
            json!([route(leave, "/{name}", own.clone())]),
        ),
        (
            "same requests",
            json!([
                route(leave, "/a/{person}", own.clone()),
                route(leave, "/{year}/b", own.clone())
            ]),
        ),
        (
            "same action and target",
            json!([
                route(leave, "/a", own.clone()),
                route(leave, "/b", own.clone())
            ]),
        ),
        (
            "same action and target",
            json!([route(leave, "/a", own), route(leave, "/{$target}/b", none)]),
        ),
    ];
    for (expected, described) in cases {
        let reason = routes(described.clone()).err().unwrap_or_default();
        assert!(reason.contains(expected), "{described}: {reason}");
    }
}

#[test]
fn an_action_can_have_a_route_for_each_target() {
    let route = |path: &str, target: &str| {
        let action = "hr.leave-request";
        json!({"action": action, "method": "PUT", "path": path, "target": target})
    };
    let described = json!([
        route("/one", "hr:company-01"),
        route("/own", "hr:leave/self")
    ]);
    let found = routes(described).unwrap().find(&Method::PUT, "/own");
    assert_eq!(found.unwrap().target.name, "hr:leave/self");
}

#[test]
fn a_target_is_there_once() {
    for second in [
        json!({"name": "hr:one", "resource": "2"}),
        json!({"name": "hr:two", "resource": "1"}),
    ] {
        let targets = json!([{"name": "hr:one", "resource": "1"}, second]);
        let targets = serde_json::from_value(targets).unwrap();
        assert!(Routes::new(&[], &types(), targets).is_err(), "{second}");
    }
}

#[test]
fn a_target_whose_resource_cannot_be_in_a_path_is_refused() {
    for resource in [
        ".", "..", "..;", "a;b", "a?", "a#b", "a%2Fb", "50%", "a/b", "a\\b", "",
    ] {
        let targets = json!([{"name": "hr:one", "resource": resource}]);
        let targets = serde_json::from_value(targets).unwrap();
        let reason = Routes::new(&[], &types(), targets).err();
        let reason = reason.unwrap().to_string();
        assert!(reason.starts_with("target hr:one: its"), "{reason}");
    }
}

#[test]
fn a_resource_that_no_parameter_can_say_is_refused() {
    // The second one is an o with a sign of its own for the two dots.
    let targets = json!([
        {"name": "files:one", "resource": "K\u{f6}ln"},
        {"name": "files:two", "resource": "Ko\u{308}ln"},
    ]);
    let routes = |route: Value| {
        let described = serde_json::from_value(json!([route])).unwrap();
        let described: Vec<Description> = described;
        let targets = serde_json::from_value(targets.clone()).unwrap();
        let routes = Routes::new(&described, &types(), targets);
        routes.err().map(|error| error.to_string())
    };
    let mut route = json!({
        "action": "file.write", "method": "POST", "path": "/files", "target": "files:one",
        "place": "location",
    });
    assert_eq!(routes(route.clone()), None);
    route["target"] = json!("files:two");
    let reason = routes(route.clone()).unwrap();
    assert!(reason.contains("files:two is not in Unicode NFC"), "{reason}");
    route.as_object_mut().unwrap().remove("place");
    assert_eq!(routes(route), None);
}

#[test]
fn it_is_known_which_places_nobody_compares() {
    let route = |action: &str, place: Value| {
        json!({"action": action, "method": "PUT", "path": format!("/{action}"),
            "target": "hr:leave/self", "place": place})
    };
    let described = json!([
        route("file.write", Value::Null),
        route("ticket.create", json!("system")),
        // A place in the calendar is where people meet, not where the entry is.
        route("calendar.write", Value::Null),
        route("hr.leave-request", json!("person")),
    ]);
    let unchecked_of = |described: Value| routes(described).unwrap().unchecked_places();
    let unchecked: Vec<_> = unchecked_of(described).into_iter().collect();
    assert_eq!(unchecked, ["location of file.write"]);
    let other = json!([route("file.write", json!("name"))]);
    assert_eq!(unchecked_of(other).len(), 1);
}

#[test]
fn a_package_does_not_describe_types_of_the_product() {
    let schema = json!({"type": "object", "properties": {}});
    for name in ["payment.create", "payment.other"] {
        let packages = json!({name: {"mode": "write", "parameters": schema}});
        let types = ActionTypes::new(serde_json::from_value(packages).unwrap());
        let reason = types.err().unwrap().to_string();
        assert!(reason.contains("name space of the product"), "{reason}");
    }
}
