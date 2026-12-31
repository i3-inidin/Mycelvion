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

/// How long a body may take to arrive.
const READ: Duration = Duration::from_secs(30);

/// Why there is no body.
#[derive(Debug)]
pub(super) enum Unread {
    /// The guardian takes no such body; the check that says so.
    Forbidden(&'static str),
    /// The connection broke, or the time was up.
    Incomplete(Cause),
}

/// Reads a body within the limits of size and time. Headers after it would be a second place for
/// everything that was checked before.
pub(super) async fn collect<B>(body: B) -> Result<Bytes, Unread>
where
    B: Body<Data = Bytes> + Send,
    B::Error: Into<Cause>,
{
    match timeout(READ, Limited::new(body, MAX_BODY).collect()).await {
        Ok(Ok(whole)) if whole.trailers().is_some() => Err(Unread::Forbidden("header")),
        Ok(Ok(whole)) => Ok(whole.to_bytes()),
        Ok(Err(error)) if error.is::<LengthLimitError>() => Err(Unread::Forbidden("size")),
        Ok(Err(error)) => Err(Unread::Incomplete(error)),
        Err(late) => Err(Unread::Incomplete(late.into())),
    }
}

impl Unread {
    /// Says how the request ends. A body in chunks is forbidden however it arrives, so an error in
    /// them is never taken for one of the connection.
    pub(super) fn stop(self, headers: &HeaderMap, catalogue: &Catalogue) -> Stop {
        match self {
            Self::Forbidden(check) => Block::unsupported(check).into(),
            Self::Incomplete(cause) if headers.contains_key(TRANSFER_ENCODING) => {
                Block::unsupported("framing").because(&cause).into()
            }
            Self::Incomplete(cause) => {
                let problem = catalogue.problem("unavailable.incomplete");
                problem.because(cause).into()
            }
        }
    }
}

#[cfg(test)]
mod tests;
