//! The listeners of a unit: one for its contracts, and one more where requests come that belong to
//! no contract, such as those a proxy passes on.

use std::sync::Arc;

use mycelvion_contract::Cause;
use mycelvion_identity::Identity;
use tokio::net::TcpListener;
use tokio::task::JoinSet;
use tokio_util::sync::CancellationToken;
use tracing::info;

use super::Failed;
use crate::{Acceptors, Host, Unfinished, listen};

/// An open listener, and who answers there.
pub(super) struct Entrance {
    listener: TcpListener,
    acceptors: Acceptors,
    host: Arc<dyn Host>,
    /// Where it listens.
    pub(super) address: String,
}

impl Entrance {
    /// Opens a listener and says in the log where it is and for what. An address without a host
    /// means every address of the machine.
    pub(super) async fn open(
        purpose: &str,
        address: &str,
        identity: &Identity,
        host: Arc<dyn Host>,
    ) -> Result<Self, Cause> {
        let opened = match address.strip_prefix(':') {
            Some(port) => TcpListener::bind(format!("[::]:{port}")).await,
            None => TcpListener::bind(address).await,
        };
        let failed = |error| Failed::new(format!("open listener on {address}"), error);
        let listener = opened.map_err(failed)?;
        let address = listener.local_addr()?.to_string();
        info!(address, "{purpose}");
        Ok(Self {
            listener,
            acceptors: Acceptors::of(identity)?,
            host,
            address,
        })
    }
}

/// The listeners that serve. They end as a whole: when one breaks, the others end, too.
pub(super) struct Entrances {
    running: JoinSet<Result<(), Unfinished>>,
    stop: CancellationToken,
}

impl Entrances {
    /// Takes the token that ends the unit.
    pub(super) fn new(stop: &CancellationToken) -> Self {
        Self {
            running: JoinSet::new(),
            stop: stop.clone(),
        }
    }

    /// Lets requests in.
    pub(super) fn serve(&mut self, entrance: Entrance) {
        let Entrance {
            listener,
            acceptors,
            host,
            ..
        } = entrance;
        let serving = listen(listener, acceptors, host, self.stop.clone());
        self.running.spawn(serving);
    }

    /// Waits until all listeners have ended.
    pub(super) async fn end(&mut self) -> Result<(), Cause> {
        let mut outcome = Ok(());
        while let Some(ended) = self.running.join_next().await {
            self.stop.cancel();
            let ended = ended.map_err(Cause::from);
            outcome = outcome.and(ended.and_then(|ended| ended.map_err(Cause::from)));
        }
        outcome
    }
}
