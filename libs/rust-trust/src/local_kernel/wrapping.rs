//! Wraps and opens data keys like K18, with wrapping keys that live as long as one test.

use std::collections::BTreeMap;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Mutex, MutexGuard, PoisonError};
use std::time::Duration;

use aws_lc_rs::error::Unspecified;
use aws_lc_rs::rand;
use base64::prelude::{BASE64_STANDARD, Engine as _};
use http::StatusCode;
use mycelvion_contract::Catalogue;
use mycelvion_service::{Answer, Outcome, Request};
use mycelvion_wire::{Hash, KeyRef, Timestamp};
use serde::Deserialize;
use serde_json::{Value, json};

use crate::keys::cipher;

/// A wrapping key, or a data key.
type Material = [u8; 32];

/// The wrapping keys by their names. Every purpose that is asked for has one.
#[derive(Default)]
pub(super) struct WrappingKeys {
    keys: Mutex<BTreeMap<String, Material>>,
    uses: AtomicU64,
}

/// Rings and data keys of the caller's own are not played here, so they are refused.
#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct WrapOrder {
    purpose: String,
    #[serde(default)]
    context: String,
}

#[derive(Deserialize)]
struct UnwrapOrder {
    key: KeyRef,
    wrapped: String,
    #[serde(default)]
    context: String,
}

impl WrappingKeys {
    /// Creates a data key.
    pub(super) fn wrap(&self, catalogue: &Catalogue, request: &Request) -> Outcome {
        let order = request.read::<WrapOrder>();
        let order = order.map_err(|error| catalogue.unexpected(error))?;
        let made = self.made(&order);
        let answer = made.map_err(|error| catalogue.unexpected(error))?;
        Ok(Answer::json(StatusCode::OK, &answer))
    }

    fn made(&self, order: &WrapOrder) -> Result<Value, Unspecified> {
        let name = format!("{}/main@1", order.purpose);
        let plaintext = random()?;
        let mut keys = self.keys();
        let key = match keys.get(&name) {
            Some(key) => *key,
            None => random()?,
        };
        keys.insert(name.clone(), key);
        let wrapped = cipher::seal(&key, &plaintext, &order.context)?;
        Ok(json!({
            "key": name,
            "wrapped": BASE64_STANDARD.encode(wrapped),
            "plaintext": BASE64_STANDARD.encode(plaintext),
            "journal": self.noted(),
        }))
    }

    /// Opens a data key for five minutes.
    pub(super) fn open(&self, catalogue: &Catalogue, request: &Request) -> Outcome {
        let order = request.read::<UnwrapOrder>();
        let order = order.map_err(|error| catalogue.unexpected(error))?;
        let name = String::from(order.key);
        let key = self.keys().get(&name).copied();
        let key = key.ok_or_else(|| catalogue.problem("invalid.not_found"))?;
        let invalid = || catalogue.problem("invalid.request");
        let wrapped = BASE64_STANDARD.decode(order.wrapped);
        let wrapped = wrapped.map_err(|error| invalid().because(error))?;
        let plaintext = cipher::open(&key, &wrapped, &order.context);
        let plaintext = plaintext.map_err(|error| invalid().because(error))?;
        let answer = json!({
            "plaintext": BASE64_STANDARD.encode(&*plaintext),
            "valid_until": Timestamp::now().after(Duration::from_mins(5)),
            "journal": self.noted(),
        });
        Ok(Answer::json(StatusCode::OK, &answer))
    }

    /// Returns the place in a journal that nobody keeps.
    fn noted(&self) -> Value {
        let sequence = self.uses.fetch_add(1, Ordering::Relaxed);
        let hash = Hash::sha256(&sequence.to_be_bytes());
        json!({"instance": "local-kernel", "sequence": sequence, "hash": hash})
    }

    fn keys(&self) -> MutexGuard<'_, BTreeMap<String, Material>> {
        self.keys.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

fn random() -> Result<Material, Unspecified> {
    let mut material = Material::default();
    rand::fill(&mut material)?;
    Ok(material)
}
