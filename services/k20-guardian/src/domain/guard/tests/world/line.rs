//! A connection to a tool that takes every payment.

use std::future::ready;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use bytes::Bytes;
use http::{Response, StatusCode};
use mycelvion_callctx::Pending;
use mycelvion_contract::Problem;

use super::catalogue;
use crate::domain::ports::Connection;
use crate::domain::rest::Onward;

/// An open connection to the tool.
pub(super) struct Line {
    pub(super) steps: Arc<Mutex<Vec<String>>>,
    pub(super) is_cut: bool,
}

impl Connection for Line {
    fn send(
        self: Box<Self>,
        request: Onward,
        within: Duration,
    ) -> Pending<'static, Result<Response<Bytes>, Problem>> {
        let step = format!(
            "{} {} in {}",
            request.method,
            request.path,
            within.as_secs()
        );
        self.steps.lock().unwrap().push(step);
        if self.is_cut {
            return Box::pin(ready(Err(catalogue().problem("unavailable.no_answer"))));
        }
        let mut answer = Response::new(Bytes::from_static(b"{}"));
        *answer.status_mut() = StatusCode::CREATED;
        Box::pin(ready(Ok(answer)))
    }
}
