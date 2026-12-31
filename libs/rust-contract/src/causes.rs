//! What is behind an error: everything that caused it, and the component that is missing.

use std::error::Error;
use std::fmt::Write as _;
use std::iter::successors;

use crate::Problem;

/// Returns an error with everything that caused it, for the log.
#[must_use]
pub fn with_causes(error: &(dyn Error + 'static)) -> String {
    let mut text = error.to_string();
    for cause in causes(error).skip(1) {
        // Writing to a text cannot fail.
        let _ = write!(text, ": {cause}");
    }
    text
}

/// Returns the problem behind an error that names the component whose failure it tells: without
/// whom something does not work, and with which code.
#[must_use]
pub fn lacking<'a>(error: &'a (dyn Error + 'static)) -> Option<&'a Problem> {
    let mut problems = causes(error).filter_map(|cause| cause.downcast_ref::<Problem>());
    problems.find(|problem| problem.provider().is_some())
}

/// Goes from an error to its first cause.
fn causes<'a>(error: &'a (dyn Error + 'static)) -> impl Iterator<Item = &'a (dyn Error + 'static)> {
    successors(Some(error), |cause| (**cause).source())
}
