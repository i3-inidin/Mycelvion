//! The unit as it runs in an installation, with stand-ins for the components around it.

use std::sync::Arc;
use std::time::Duration;

use mycelvion_contract::Cause;
use mycelvion_identity::local_ca::LocalAuthority;
use mycelvion_service::local_installation::{Collector, Reserved, run_while};
use mycelvion_service::{Settings, run};
use mycelvion_trust::local_kernel::LocalKernel;
use tokio::io::{AsyncReadExt, AsyncWriteExt};
use tokio::net::TcpStream;
use tokio::time::sleep;
use tokio_util::sync::CancellationToken;

use crate::caller::Caller;
use crate::postgres::TestDatabase;
use crate::privacy::Privacy;

/// The unit and what is around it.
pub struct Running {
    /// Plays the other components.
    pub kernel: LocalKernel,
    /// Plays K17.
    pub privacy: Privacy,
    /// Keeps what the unit reports.
    pub collector: Collector,
    /// The address of the unit.
    pub address: String,
    health: String,
}

impl Running {
    /// Waits until the health of the unit answers with a text.
    pub async fn shows(&self, wanted: &str) {
        self.tells(wanted, |answer| answer.contains(wanted)).await;
    }

    /// Waits until the unit is ready and misses nothing.
    pub async fn is_whole(&self) {
        let is_ready = |answer: &str| answer.contains(r#""ready":true"#);
        let is_whole = |answer: &str| is_ready(answer) && !answer.contains("notices");
        self.tells("unit without a notice", is_whole).await;
    }

    /// Waits until the unit is ready and has tried to compare its keys, whatever came of it.
    pub async fn has_compared(&self) {
        let is_ready = |answer: &str| answer.contains(r#""ready":true"#);
        let has_tried = |answer: &str| is_ready(answer) && !answer.contains("not compared yet");
        self.tells("unit that has compared", has_tried).await;
    }

    /// Asks for the health of the unit until the answer is as it should be.
    async fn tells(&self, wanted: &str, is_right: impl Fn(&str) -> bool) {
        let mut answer = String::new();
        for _ in 0..600 {
            if let Ok(mut stream) = TcpStream::connect(&self.health).await {
                let request = "GET /readyz HTTP/1.1\r\nhost: k18\r\nconnection: close\r\n\r\n";
                stream.write_all(request.as_bytes()).await.unwrap();
                answer.clear();
                stream.read_to_string(&mut answer).await.unwrap();
            }
            if is_right(&answer) {
                return;
            }
            sleep(Duration::from_millis(50)).await;
        }
        panic!("no {wanted} in {answer}");
    }

    /// Returns a component that calls the unit.
    pub async fn caller(&self, component: &str) -> Caller {
        let identity = self.kernel.installation.identity(component).await;
        Caller::new(&identity.unwrap(), &self.address)
    }
}

/// Runs the unit with settings from its environment until it is told to stop.
pub async fn unit(
    authority: Arc<LocalAuthority>,
    values: Vec<(&'static str, String)>,
    stop: CancellationToken,
) -> Result<(), Cause> {
    let settings = Settings::new("k18", move |name| {
        let name = name.strip_prefix("MYCELVION_K18_")?;
        let found = values.iter().find(|(other, _)| *other == name);
        found.map(|(_, value)| value.into())
    });
    let unit = k18_keys::component().enrolled_by(move |name| {
        let authority = Arc::clone(&authority);
        Box::pin(async move { authority.identity(name.component()).await })
    });
    run(unit, settings, stop).await
}

/// Runs the unit with the key store for development while a test looks at it.
pub async fn watch(database: &TestDatabase, look: impl AsyncFnOnce(&Running)) {
    watch_with(database, Vec::new(), look).await;
}

/// Runs the unit with settings of a test, which come before the usual ones, while the test looks at
/// it.
pub async fn watch_with(
    database: &TestDatabase,
    others: Vec<(&'static str, String)>,
    look: impl AsyncFnOnce(&Running),
) {
    let kernel = LocalKernel::start_in(database.installation()).await;
    watch_in(kernel.unwrap(), database, others, look).await;
}

/// Does the same with components around the unit that have something to say already.
pub async fn watch_in(
    kernel: LocalKernel,
    database: &TestDatabase,
    others: Vec<(&'static str, String)>,
    look: impl AsyncFnOnce(&Running),
) {
    let privacy = Privacy::start(&kernel.installation).await;
    let collector = kernel.installation.collect().await.unwrap();
    let (server, health) = (Reserved::new().unwrap(), Reserved::new().unwrap());
    let mut values = others;
    values.extend(database.settings());
    values.extend([
        ("INSTALLATION", "test".to_owned()),
        ("PROFILE", "development".to_owned()),
        ("LISTEN", server.address.clone()),
        ("HEALTH_LISTEN", health.address.clone()),
        ("ISSUER", "https://k02.test".to_owned()),
        ("K02_ADDRESS", kernel.revoked.address().to_owned()),
        ("K13_ADDRESS", kernel.chain.address().to_owned()),
        ("K14_ADDRESS", kernel.halts.address().to_owned()),
        ("K15_COLLECTOR_ADDRESS", collector.address().to_owned()),
        ("K17_ADDRESS", privacy.address.clone()),
        ("TELEMETRY_INTERVAL", "1s".to_owned()),
    ]);
    let authority = Arc::clone(kernel.installation.authority());
    let running = Running {
        kernel,
        privacy,
        collector,
        address: format!("https://{}", server.address),
        health: health.address.clone(),
    };
    let ended = run_while(|stop| unit(authority, values, stop), look(&running)).await;
    ended.unwrap();
}

/// Waits until something has got around.
pub async fn until(mut is_so: impl AsyncFnMut() -> bool) {
    for _ in 0..400 {
        if is_so().await {
            return;
        }
        sleep(Duration::from_millis(50)).await;
    }
    panic!("it did not get around");
}
