//! A unit that runs while a test looks at it.

use mycelvion_contract::Cause;
use tokio::select;
use tokio_util::sync::CancellationToken;

/// Runs a unit until the test has seen enough, and then lets it end in order. The unit gets the
/// token that stops it.
///
/// # Errors
///
/// Returns why the unit has failed. When it ends before the test does, the test goes no further.
pub async fn run_while<U>(
    unit: impl FnOnce(CancellationToken) -> U,
    look: impl Future<Output = ()>,
) -> Result<(), Cause>
where
    U: Future<Output = Result<(), Cause>>,
{
    let stop = CancellationToken::new();
    let mut running = Box::pin(unit(stop.clone()));
    select! {
        biased;
        ended = &mut running => {
            ended?;
            return Err("the unit ended before the test did".into());
        }
        () = Box::pin(look) => stop.cancel(),
    }
    running.await
}
