//! What a caller gets when a body matches the contract and its component cannot read it.

use std::future::ready;
use std::sync::Arc;

use http::{Method, StatusCode};
use mycelvion_contract::Problem;
use mycelvion_service::{Answer, Outcome, Parts, Provided, Request};
use serde::Deserialize;
use serde_json::json;

use crate::installation::{CONTRACT, catalogue};
use crate::requests::{parts, request, send, server};

/// A note of which the component wants to know more than the contract promises: there is always a
/// count, and it is small.
#[derive(Deserialize)]
struct Counted {
    count: u8,
    more: Option<Vec<u8>>,
}

/// Answers with the count of a note.
fn count(request: &Request) -> Outcome {
    let read = request.read::<Counted>();
    let note = read.map_err(|error| error.problem(&catalogue("k09")))?;
    let more = note.more.unwrap_or_default();
    let answer = json!({"text": "counted", "count": note.count, "more": more});
    Ok(Answer::json(StatusCode::CREATED, &answer))
}

#[tokio::test]
async fn a_whole_number_in_another_form_is_a_mistake_of_the_caller() {
    let provided = Provided::new(CONTRACT).unwrap();
    let handler = |_, request: Request| ready(count(&request));
    let server = server(Parts {
        provided: vec![provided.handle("writeNote", &Arc::new(()), handler)],
        ..parts(&Arc::default())
    });
    let wrong = Some("k09.invalid.request");
    let defect = Some("k09.internal.unexpected");
    let cases = [
        (r#"{"text":"a","count":2}"#, None, ""),
        (r#"{"text":"a","count":2.0}"#, wrong, "/count"),
        (r#"{"text":"a","count":2e0}"#, wrong, "/count"),
        (r#"{"text":"a","count":1e30}"#, wrong, "/count"),
        (
            r#"{"text":"a","count":2,"more":[1,2,3.0,4,5.0]}"#,
            wrong,
            "/more/2, /more/4",
        ),
        // The contract also has notes without a count or with a large one.
        (r#"{"text":"a","count":300}"#, defect, ""),
        (r#"{"text":"a"}"#, defect, ""),
    ];
    for (body, code, place) in cases {
        let problem = send(&server, "k05", request(&Method::POST, "/v1/notes", body)).await;
        assert_eq!(problem.as_ref().map(Problem::code), code, "{body}");
        let detail = problem.as_ref().and_then(Problem::detail);
        let expected = if code == wrong {
            format!("a value in the body is malformed: {place}")
        } else {
            String::new()
        };
        assert_eq!(detail.unwrap_or_default(), expected, "{body}");
    }
}
