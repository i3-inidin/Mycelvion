//! The operations `wrap` and `unwrap`.

use std::sync::Arc;

use base64::Engine;
use base64::engine::general_purpose::STANDARD;
use http::StatusCode;
use mycelvion_service::{Answer, Outcome, Request};
use mycelvion_wire::{KeyRef, Timestamp};
use serde::{Deserialize, Serialize};
use zeroize::Zeroizing;

use super::{Api, from_base64};
use crate::domain::Refusal;
use crate::domain::facade::{UnwrapOrder, WrapOrder};
use crate::domain::journal::JournalRef;
use crate::domain::rings::Ring;

/// The body of a request to wrap.
#[derive(Deserialize)]
struct WrapRequest {
    purpose: String,
    ring: Option<String>,
    data_key: Option<String>,
    #[serde(default)]
    context: String,
}

/// The body of its answer.
#[derive(Serialize)]
struct WrapResult<'a> {
    key: KeyRef,
    wrapped: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    plaintext: Option<&'a str>,
    journal: JournalRef,
}

/// The body of a request to unwrap.
#[derive(Deserialize)]
struct UnwrapRequest {
    key: KeyRef,
    wrapped: String,
    #[serde(default)]
    context: String,
}

/// The body of its answer.
#[derive(Serialize)]
struct UnwrapResult<'a> {
    plaintext: &'a str,
    valid_until: Timestamp,
    journal: JournalRef,
}

impl WrapRequest {
    fn order(self) -> Result<WrapOrder, Refusal> {
        let ring = self.ring.as_deref().map(Ring::parse).transpose();
        let data_key = self.data_key.map(|text| {
            let fault = "data_key is not 16 to 64 bytes in Base64";
            let text = Zeroizing::new(text);
            let data_key = Zeroizing::new(from_base64(&text, fault)?);
            if (16..=64).contains(&data_key.len()) {
                Ok(data_key)
            } else {
                Err(Refusal::Invalid(fault))
            }
        });
        Ok(WrapOrder {
            purpose: self.purpose,
            ring: ring.map_err(|_| Refusal::Invalid("there is no such ring"))?,
            data_key: data_key.transpose()?,
            context: self.context,
        })
    }
}

impl UnwrapRequest {
    fn order(self) -> Result<UnwrapOrder, Refusal> {
        Ok(UnwrapOrder {
            wrapped: from_base64(&self.wrapped, "wrapped is not Base64")?,
            key: self.key,
            context: self.context,
        })
    }
}

/// Makes a data key or takes that of the caller, and wraps it.
pub(super) async fn wrap(api: Arc<Api>, request: Request) -> Outcome {
    let body: WrapRequest = api.read(&request)?;
    let order = api.told(body.order())?;
    let wrapped = api.told(api.facade.wrap(&request.call, order).await)?;
    let plaintext = wrapped.plaintext;
    let plaintext = plaintext.map(|key| Zeroizing::new(STANDARD.encode(&*key)));
    let result = WrapResult {
        key: wrapped.key,
        wrapped: STANDARD.encode(&wrapped.wrapped),
        plaintext: plaintext.as_deref().map(String::as_str),
        journal: wrapped.entry,
    };
    Ok(Answer::json(StatusCode::OK, &result))
}

/// Opens a wrapped data key.
pub(super) async fn unwrap(api: Arc<Api>, request: Request) -> Outcome {
    let body: UnwrapRequest = api.read(&request)?;
    let order = api.told(body.order())?;
    let opened = api.told(api.facade.unwrap(&request.call, order).await)?;
    let plaintext = Zeroizing::new(STANDARD.encode(&*opened.plaintext));
    let result = UnwrapResult {
        plaintext: &plaintext,
        valid_until: opened.valid_until,
        journal: opened.entry,
    };
    Ok(Answer::json(StatusCode::OK, &result))
}
