//! The key service of K18: the only way to the keys of an installation (K18 LLD, sections 1 to 4).
//! Here is only what connects its parts.

pub mod adapters;
pub mod api;
pub mod config;
pub mod domain;

use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::Verifier;
use mycelvion_contract::{Cause, with_causes};
use mycelvion_service::{Base, Component, Parts, Server};
use mycelvion_trust::Kernel;
use tokio::sync::watch;
use tokio::time::sleep;
use tracing::{info, warn};

use crate::adapters::database::{Access, Database, Entries};
use crate::adapters::test_store::TestStore;
use crate::api::{Api, Refusals};
use crate::config::Config;
use crate::domain::facade::{Facade, Ports};
use crate::domain::journal::Journal;
use crate::domain::rules::Rules;

/// The version of the program; the build of the image sets it.
const VERSION: &str = match option_env!("MYCELVION_VERSION") {
    Some(version) => version,
    None => "development",
};

/// The only profile in which the key store for development may be used (K18 LLD 4.4).
const DEVELOPMENT: &str = "development";

/// The time between two signs of life of the key store, and between two looks at what is due.
const PULSE: Duration = Duration::from_secs(5);

/// The time until something that has failed is tried again. Every attempt is in the journal.
const AGAIN: Duration = Duration::from_secs(30);

/// Describes the unit. It has the number of the component, because it answers its main contract.
#[must_use]
pub fn component() -> Component<impl AsyncFnOnce(&mut Base) -> Result<Server, Cause>> {
    Component::new("k18", VERSION, api::ERRORS, build)
}

/// Connects the unit.
async fn build(base: &mut Base) -> Result<Server, Cause> {
    if base.profile != DEVELOPMENT {
        let profile = &base.profile;
        let reason = "the only key store so far is the one for development";
        return Err(format!("{reason}, which the profile {profile} does not allow").into());
    }
    let config = Config::read(&mut base.settings);
    let mut kernel = Kernel::new(base);
    let (halts, cutoffs) = (kernel.halts(false)?, kernel.revocations()?);
    base.settings.check()?;
    let access = Arc::new(Access::new(config.database, Arc::clone(&base.identity)));
    let table = open(base, &access).await?;
    let (entries, writer) = Entries::new(access);
    base.run("journal", writer);
    let journal: Arc<dyn Journal> = Arc::new(entries);
    let ports = Ports {
        table,
        store: Arc::new(TestStore::open(config.keys)?),
        journal: Arc::clone(&journal),
        halts,
    };
    let facade = Arc::new(Facade::new(Rules::parse(api::RULES)?, ports));
    look_after(base, &facade).await;
    let keys = Arc::clone(&facade);
    let verifier = Verifier::new(&config.issuer, base.name.number(), keys, cutoffs)?;
    let catalogue = Arc::clone(&base.catalogue);
    let refusals = Refusals::new(journal, Arc::clone(&catalogue));
    let api = Arc::new(Api::new(facade, Arc::clone(&catalogue)));
    let server = Server::new(Parts {
        catalogue,
        provided: vec![api::provided(&api)?],
        verifier: Some(verifier),
        // The facade asks for halts itself, because some purposes go on during one.
        gate: None,
        recorder: Some(Arc::new(refusals)),
    });
    Ok(server?)
}

/// Opens the database as soon as it answers. Without it the unit is not ready.
async fn open(base: &Base, access: &Arc<Access>) -> Result<Arc<Database>, Cause> {
    let opened = base.wait_for("database", async || {
        let opened = Database::open(Arc::clone(access)).await;
        opened.map_err(|refusal| api::problem(&base.catalogue, refusal).into())
    });
    let database = Arc::new(opened.await?);
    base.run("database", Arc::clone(&database).watch());
    let watched = Arc::clone(&database);
    base.health.add("database", move || watched.outage());
    Ok(database)
}

/// Lets the key store show what it can do, now and as long as the unit runs. Without any key that
/// works the unit is not ready.
async fn look_after(base: &Base, facade: &Arc<Facade>) {
    facade.look_after_store().await;
    base.run("key store", watch_store(Arc::clone(facade)));
    let watched = Arc::clone(facade);
    base.health.add("key store", move || watched.outage());
    let watched = Arc::clone(facade);
    base.health
        .add_notice("not served", move || watched.unserved());
    let (failed, failure) = watch::channel(None);
    base.run("upkeep", keep_house(Arc::clone(facade), failed));
    base.health
        .add_notice("upkeep", move || failure.borrow().clone());
}

/// Looks after the key store again and again, and logs every change. It never ends by itself.
async fn watch_store(facade: Arc<Facade>) -> Cause {
    let mut seen = Some("nothing is known".to_owned());
    loop {
        let missing = facade.outage().or_else(|| facade.unserved());
        if missing != seen {
            if let Some(error) = &missing {
                warn!(error, "the key store does not serve everything");
            } else {
                info!("the key store serves every purpose");
            }
        }
        seen = missing;
        sleep(PULSE).await;
        facade.look_after_store().await;
    }
}

/// Does again and again what is due for the keys, and logs every change of what fails. It never
/// ends by itself.
async fn keep_house(facade: Arc<Facade>, failed: watch::Sender<Option<String>>) -> Cause {
    loop {
        let failure = facade.keep_house().await.err();
        let failure = failure.map(|refusal| with_causes(&refusal));
        let known = failed.send_replace(failure.clone());
        if known != failure {
            if let Some(error) = &failure {
                warn!(error, "the keys are not looked after");
            } else {
                info!("the keys are looked after again");
            }
        }
        sleep(if failure.is_some() { AGAIN } else { PULSE }).await;
    }
}
