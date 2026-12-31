//! The reception of a unit, where other components come in. It is open as soon as the unit has its
//! certificate. From then on the unit says how it is (contract `k18.unit-health.v1`, K18 LLD 5.6);
//! everything else is the affair of its component, once that is there.

use std::future::ready;
use std::sync::{Arc, OnceLock};

use bytes::Bytes;
use http::{Request, Response, StatusCode};
use http_body_util::Full;
use hyper::body::Incoming;
use mycelvion_callctx::Pending;
use mycelvion_contract::{Catalogue, Cause};

use super::Health;
use crate::telemetry::Telemetry;
use crate::{Answer, Host, Parts, Provided, Server};

/// The interface that every unit has, whatever its component provides.
pub(super) const CONTRACT: &[u8] = include_bytes!("../generated/k18.unit-health.v1.json");

/// Answers the requests of other components.
pub(super) struct Reception {
    /// Has the operation of every unit. It needs neither the evidence chain nor a halt state,
    /// because people want to know how a unit is just when these are missing.
    frame: Arc<Server>,
    component: OnceLock<Arc<Server>>,
}

impl Reception {
    /// Returns a reception that leads to no component yet.
    pub(super) fn new(
        catalogue: Arc<Catalogue>,
        telemetry: Telemetry,
        health: &Arc<Health>,
    ) -> Result<Self, Cause> {
        let provided = Provided::new(CONTRACT)?.handle("getUnitHealth", health, |health, _| {
            ready(Ok(Answer::json(StatusCode::OK, &health.report().state)))
        });
        let frame = Server::new(Parts {
            catalogue,
            provided: vec![provided],
            verifier: None,
            gate: None,
            recorder: None,
        })?;
        Ok(Self {
            frame: Arc::new(frame.before_the_component().reporting_to(telemetry)),
            component: OnceLock::new(),
        })
    }

    /// Lets requests through to the component from now on.
    pub(super) fn open(&self, component: Arc<Server>) {
        // A unit starts once, so there is none yet.
        let _ = self.component.set(component);
    }
}

impl Host for Reception {
    fn respond(
        self: Arc<Self>,
        caller: Option<Arc<str>>,
        request: Request<Incoming>,
    ) -> Pending<'static, Response<Full<Bytes>>> {
        let component = self.component.get();
        let component = component.filter(|_| !self.frame.provides(&request));
        Arc::clone(component.unwrap_or(&self.frame)).respond(caller, request)
    }

    fn finish(&self) -> Pending<'_, ()> {
        Box::pin(async move {
            self.frame.finish().await;
            if let Some(component) = self.component.get() {
                component.finish().await;
            }
        })
    }

    /// Everybody needs a certificate until the component is there and says whether it has something
    /// for callers without one.
    fn allows_anonymous(&self) -> bool {
        let component = self.component.get();
        component.is_some_and(|component| component.allows_anonymous())
    }
}
