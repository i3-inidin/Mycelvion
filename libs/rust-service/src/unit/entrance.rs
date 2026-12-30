//! The listeners of a unit: one for its contracts, and one more where requests come that belong to
//! no contract, such as those a proxy passes on.

use std::sync::Arc;

use mycelvion_contract::Cause;
use mycelvion_identity::Acceptor;
use tokio::net::TcpListener;
use tokio::task::JoinSet;
use tokio_util::sync::CancellationToken;

use super::Failed;
use crate::{Host, listen};

/// An open listener, and who answers there.
pub(super) struct Entrance {
    pub(super) listener: TcpListener,
    pub(super) acceptor: Acceptor,
    pub(super) host: Arc<dyn Host>,
}

/// Opens a listener. An address without a host means every address of the machine.
pub(super) async fn open(address: &str) -> Result<TcpListener, Failed> {
    let opened = match address.strip_prefix(':') {
        Some(port) => TcpListener::bind(format!("[::]:{port}")).await,
        None => TcpListener::bind(address).await,
    };
    opened.map_err(|error| Failed::new(format!("open listener on {address}"), error))
}

/// Serves on all listeners of a started unit. It ends as a whole: when one listener breaks, the
/// others end, too.
pub(super) async fn serve(entrances: Vec<Entrance>, stop: &CancellationToken) -> Result<(), Cause> {
    let mut running = JoinSet::new();
    for entrance in entrances {
        let Entrance {
            listener,
            acceptor,
            host,
        } = entrance;
        running.spawn(listen(listener, acceptor, host, stop.clone()));
    }
    let mut outcome = Ok(());
    while let Some(ended) = running.join_next().await {
        stop.cancel();
        let ended = ended.map_err(Cause::from);
        outcome = outcome.and(ended.and_then(|ended| ended.map_err(Cause::from)));
    }
    outcome
}
