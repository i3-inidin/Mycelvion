//! Evidence and halts over real connections to stand-ins of K02, K13 and K14.

mod evidence;
mod halts;
mod unit;

/// The contract of K14.
const HALTS: &[u8] = include_bytes!("../../src/generated/k14.halt.v1.json");
