//! A unit that takes requests beside its contracts, as a proxy does.

use std::future::ready;
use std::sync::Arc;

use bytes::Bytes;
use http::{Request, Response, StatusCode};
use http_body_util::{BodyExt, Full};
use hyper::body::Incoming;
use mycelvion_callctx::Pending;
use serde_json::json;

use super::watched::{Log, refusal, watch};
use super::{authority, component, read, server};
use crate::{Accounts, Base, Host, Visit};

/// Answers with what it knows about a request.
struct Echo(Accounts);

impl Host for Echo {
    fn respond(
        self: Arc<Self>,
        caller: Option<Arc<str>>,
        request: Request<Incoming>,
    ) -> Pending<'static, Response<Full<Bytes>>> {
        let visit = Visit::new("echo", caller.as_deref());
        let caller = caller.as_deref().unwrap_or("nobody");
        let text = format!("{caller} asks for {}", request.uri().path());
        self.0.answered(&visit, StatusCode::OK);
        Box::pin(ready(Response::new(Full::from(text))))
    }

    fn finish(&self) -> Pending<'_, ()> {
        Box::pin(ready(()))
    }
}

#[tokio::test]
async fn a_unit_takes_requests_beside_its_contracts() {
    let authority = authority();
    let unit = component(&authority, async |base: &mut Base| {
        let echo = Arc::new(Echo(base.accounts(None)));
        base.listen("127.0.0.1:0", echo).await?;
        server(base)
    });
    let ended = watch(unit, async |log: &Log| {
        log.report(r#""ready":true"#).await;
        let caller = authority.identity("k05").await.unwrap();
        let address = format!("https://{}/a/b", log.address("listening").await);
        let transport = caller.transport("k09").unwrap();
        let answer = transport.get(address.parse().unwrap()).await.unwrap();
        let text = answer.into_body().collect().await.unwrap().to_bytes();
        assert_eq!(text, "k05 asks for /a/b");
        let lines = log.lines();
        let line = lines.iter().find(|line| line["operation"] == "echo");
        let line = line.unwrap();
        assert_eq!(line["msg"], "request answered");
        assert_eq!(
            (&line["caller"], &line["status"]),
            (&json!("k05"), &json!(200))
        );
        let note = read(&authority, &log.address("ready").await).await;
        assert_eq!(note["text"], "hello");
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_unit_does_not_start_without_one_of_its_listeners() {
    let unit = component(&authority(), async |base: &mut Base| {
        let echo = Arc::new(Echo(base.accounts(None)));
        base.listen("192.0.2.1:80", echo).await?;
        server(base)
    });
    let refusal = refusal(unit).await;
    let expected = "start k09: open listener on 192.0.2.1:80";
    assert!(refusal.starts_with(expected), "{refusal}");
}
