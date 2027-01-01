//! The body of a request to the tool. One that is forbidden is a block, and one that did not arrive
//! says nothing about the request (K20 LLD 2.4).

use std::time::Duration;

use bytes::Bytes;
use http::HeaderMap;
use http::header::TRANSFER_ENCODING;
use http_body::Body;
use http_body_util::{BodyExt, LengthLimitError, Limited};
use mycelvion_contract::{Catalogue, Cause};
use tokio::time::timeout;

use crate::domain::block::Block;
use crate::domain::ports::Stop;
use crate::domain::rest::MAX_BODY;

/// How long a body may take to arrive, when the sender waits that long.
const READ: Duration = Duration::from_secs(30);

/// Why there is no body.
#[derive(Debug)]
pub(super) enum Unread {
    /// The guardian takes no such body; the check that says so.
    Forbidden(&'static str),
    /// The connection broke, or the body took too long.
    Incomplete(Cause),
    /// The sender does not wait any longer.
    Late(Cause),
}

/// Reads a body within the limits of size and time, and while the sender has time left. Headers
/// after it would be a second place for everything that was checked before.
pub(super) async fn collect<B>(body: B, left: Option<Duration>) -> Result<Bytes, Unread>
where
    B: Body<Data = Bytes> + Send,
    B::Error: Into<Cause>,
{
    let left = left.filter(|left| *left < READ);
    let whole = Limited::new(body, MAX_BODY).collect();
    match timeout(left.unwrap_or(READ), whole).await {
        Ok(Ok(whole)) if whole.trailers().is_some() => Err(Unread::Forbidden("header")),
        Ok(Ok(whole)) => Ok(whole.to_bytes()),
        Ok(Err(error)) if error.is::<LengthLimitError>() => Err(Unread::Forbidden("size")),
        Ok(Err(error)) => Err(Unread::Incomplete(error)),
        Err(late) if left.is_some() => Err(Unread::Late(late.into())),
        Err(late) => Err(Unread::Incomplete(late.into())),
    }
}

impl Unread {
    /// Says how the request ends. A body in chunks is forbidden however it arrives, so an error in
    /// them is never taken for one of the connection.
    pub(super) fn stop(self, headers: &HeaderMap, catalogue: &Catalogue) -> Stop {
        let (code, cause) = match self {
            Self::Forbidden(check) => return Block::unsupported(check).into(),
            Self::Incomplete(cause) => ("unavailable.incomplete", cause),
            Self::Late(cause) => ("unavailable.deadline", cause),
        };
        if headers.contains_key(TRANSFER_ENCODING) {
            return Block::unsupported("framing").because(&cause).into();
        }
        catalogue.problem(code).because(cause).into()
    }
}

#[cfg(test)]
mod tests;
