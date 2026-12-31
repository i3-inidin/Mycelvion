//! The start of the unit from its settings, and how it follows halts.

use mycelvion_contract::with_causes;
use mycelvion_trust::halt::Scope;

use super::running::{Around, CONFIGURATION, Unit};

#[tokio::test]
async fn the_unit_starts_from_its_settings_and_follows_halts() {
    let around = Around::start().await;
    let ended = around.watch(CONFIGURATION, async |unit: Unit| {
        unit.is_ready().await;
        around.kernel.halts.set(&[(Scope::Installation, "")]);
        unit.answers("k20.halted.halt").await;
        around.kernel.halts.set(&[]);
        unit.is_ready().await;
    });
    ended.await.unwrap();
}

#[tokio::test]
async fn a_guardian_without_a_valid_document_does_not_start() {
    let around = Around::start().await;
    // Any file that is no document of a guardian.
    let other = concat!(env!("CARGO_MANIFEST_DIR"), "/unit.json");
    let ended = around.watch(other, async |_: Unit| {}).await;
    let fault = with_causes(ended.unwrap_err().as_ref());
    assert!(
        fault.contains("the configuration of the guardian"),
        "{fault}"
    );
}
