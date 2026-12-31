//! A unit that runs while a test looks at it.

use std::future::{pending, ready};

use mycelvion_service::local_installation::run_while;

#[tokio::test]
async fn a_unit_that_ends_before_the_test_says_why() {
    let ended = run_while(|_| ready(Err("no address".into())), pending()).await;
    assert_eq!(ended.unwrap_err().to_string(), "no address");
    let ended = run_while(|_| ready(Ok(())), pending()).await;
    let reason = ended.unwrap_err().to_string();
    assert_eq!(reason, "the unit ended before the test did");
}

#[tokio::test]
async fn a_unit_ends_in_order_after_the_test() {
    for fault in [None, Some("no order")] {
        let unit = run_while(
            |stop| async move {
                stop.cancelled().await;
                fault.map_or(Ok(()), |reason| Err(reason.into()))
            },
            ready(()),
        );
        let reason = unit.await.err().map(|cause| cause.to_string());
        assert_eq!(reason.as_deref(), fault);
    }
}
