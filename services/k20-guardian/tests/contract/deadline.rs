//! A sender that waits no longer than the guardian works still learns what became of its request.

use std::time::Duration;

use mycelvion_callctx::Call;
use mycelvion_wire::Timestamp;
use tokio::time::timeout;

use super::proxy::{ORDER, TOKEN, request};
use super::running::{Around, Unit};

/// How long the sender waits, and the tool would have more time.
const PATIENCE: Duration = Duration::from_secs(4);

#[tokio::test]
async fn the_sender_still_waits_when_the_time_of_the_tool_is_over() {
    let around = Around::start().await;
    let ended = around.watch(&around.configuration, async |unit: Unit| {
        unit.is_ready().await;
        around.tool.says(None);
        let call = Call {
            deadline: Some(Timestamp::now().after(PATIENCE)),
            ..Call::start("system.tool-call")
        };
        let payment = request(&around, &call, &ORDER);
        let left = call.time_left().unwrap();
        let told = timeout(left, unit.sender.send(payment)).await;
        let told = told.unwrap();

        // The request has reached the tool, so the guardian must not say that nothing was sent.
        assert_eq!(around.tool.arrived().len(), 1);
        assert_eq!(told.guardian, "unanswered", "{told:?}");
        assert_eq!(told.body["code"], "k20.unavailable.no_answer");
        assert_eq!(told.body["token"], TOKEN);
    });
    ended.await.unwrap();
}
