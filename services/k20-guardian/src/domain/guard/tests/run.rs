//! Sends the payment through a guardian in a world.

use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::Call;

use super::super::{Guard, Knowledge, Outcome, Ports};
use super::world::{World, catalogue};
use crate::domain::limits::{Allowance, Domains, Limits};
use crate::domain::receipt::Receipts;
use crate::domain::sample::{Sent, translator};
use crate::domain::token::{Tokens, Tool};

const PATIENCE: Duration = Duration::from_secs(30);

/// Returns the request for the payment in this world.
pub(super) fn request(world: &World) -> Sent {
    let mut request = world.forger.as_ref().unwrap_or(&world.sample).request();
    (world.change)(&mut request);
    request
}

/// Returns a guardian in this world.
pub(super) fn guard(world: &Arc<World>) -> Guard {
    let clock = Arc::clone(world);
    let own = Knowledge {
        tool: Tool {
            id: "erp-payments".to_owned(),
            versions: vec!["3.2.0".to_owned()],
        },
        translator: translator(),
        tokens: Tokens::new().unwrap(),
        receipts: Receipts::new().unwrap(),
        allowance: Allowance::new(Limits::default(), Domains::default()),
        catalogue: catalogue(),
        patience: PATIENCE,
        clock: Box::new(move || clock.now()),
    };
    let ports = Ports {
        halts: world.clone(),
        keys: world.clone(),
        ledger: world.clone(),
        prohibitions: world.clone(),
        recipients: world.clone(),
        memory: world.clone(),
        way: world.clone(),
        evidence: world.clone(),
        blocks: world.clone(),
    };
    Guard::new(own, ports)
}

/// Sends the payment through a guardian in this world.
pub(super) async fn pass(world: &Arc<World>, call: &Call) -> Outcome {
    let request = request(world);
    guard(world).pass(call, request.arrived()).await
}
