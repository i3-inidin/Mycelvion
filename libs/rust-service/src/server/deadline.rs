//! The end of a call. An answer that is ready only when its caller stops waiting reaches nobody.
//! Then the caller, its log and K15 see a component that is silent, and cannot tell it from one
//! that is gone.

use std::time::Duration;

use mycelvion_callctx::Call;

/// A tenth of the time that a call has left, but never more than [`ANSWER_TIME`], is for the
/// answer.
const ANSWER_SHARE: u32 = 10;
const ANSWER_TIME: Duration = Duration::from_millis(200);

/// Gives a call an earlier deadline, so that its work ends while the caller still waits and can
/// learn that the time was too short. Everything behind the call sees only this deadline, also the
/// components it asks. A [`Server`](crate::Server) does this by itself; it is here for any other
/// [`Host`](crate::Host).
#[must_use]
pub fn in_time(call: Call) -> Call {
    let left = call.time_left().unwrap_or_default();
    let early = ANSWER_TIME.min(left / ANSWER_SHARE);
    Call {
        deadline: call.deadline.map(|end| end.before(early)),
        ..call
    }
}
