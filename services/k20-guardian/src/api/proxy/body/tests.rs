//! Which bodies are forbidden, and which have only not arrived.

use std::convert::Infallible;
use std::future::ready;
use std::io;
use std::pin::Pin;
use std::task::{Context, Poll};

use bytes::Bytes;
use http::{HeaderMap, HeaderValue};
use http_body::{Body, Frame};
use http_body_util::{BodyExt, Full};
use mycelvion_contract::{Catalogue, Cause};

use super::{TRANSFER_ENCODING, collect};
use crate::api::ERRORS;
use crate::domain::ports::Stop;
use crate::domain::rest::MAX_BODY;

/// A body that never arrives as a whole.
enum Faulty {
    /// The connection breaks.
    Broken,
    /// Nothing comes any more.
    Silent,
}

impl Body for Faulty {
    type Data = Bytes;
    type Error = io::Error;

    fn poll_frame(
        self: Pin<&mut Self>,
        _: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Bytes>, io::Error>>> {
        match *self {
            Self::Broken => Poll::Ready(Some(Err(io::ErrorKind::UnexpectedEof.into()))),
            Self::Silent => Poll::Pending,
        }
    }
}

/// Returns the check of the block or the code of the error with which a request ends.
async fn end<B>(body: B, headers: &HeaderMap) -> String
where
    B: Body<Data = Bytes> + Send,
    B::Error: Into<Cause>,
{
    let catalogue = Catalogue::load("k20", ERRORS).unwrap();
    match collect(body).await.unwrap_err().stop(headers, &catalogue) {
        Stop::Blocked(block) => block.check.to_owned(),
        Stop::Missing(problem) => problem.code().to_owned(),
    }
}

#[tokio::test]
async fn a_body_is_read_within_limits_and_has_nothing_after_it() {
    let headers = HeaderMap::new();
    let whole = collect(Full::<Bytes>::from(vec![b' '; MAX_BODY])).await;
    assert_eq!(whole.unwrap().len(), MAX_BODY);
    let large = Full::<Bytes>::from(vec![b' '; MAX_BODY + 1]);
    assert_eq!(end(large, &headers).await, "size");
    let late = HeaderMap::from_iter([(TRANSFER_ENCODING, HeaderValue::from_static("chunked"))]);
    let late = ready(Some(Ok::<_, Infallible>(late)));
    let trailers = Full::<Bytes>::from("{}").with_trailers(late);
    assert_eq!(end(trailers, &headers).await, "header");
}

#[tokio::test(start_paused = true)]
async fn a_body_that_does_not_arrive_is_no_block() {
    let headers = HeaderMap::new();
    for body in [Faulty::Broken, Faulty::Silent] {
        assert_eq!(end(body, &headers).await, "k20.unavailable.incomplete");
    }
}

#[tokio::test(start_paused = true)]
async fn a_body_in_chunks_is_forbidden_also_when_it_does_not_arrive() {
    let chunks = HeaderValue::from_static("chunked");
    let headers = HeaderMap::from_iter([(TRANSFER_ENCODING, chunks)]);
    for body in [Faulty::Broken, Faulty::Silent] {
        assert_eq!(end(body, &headers).await, "framing");
    }
}
