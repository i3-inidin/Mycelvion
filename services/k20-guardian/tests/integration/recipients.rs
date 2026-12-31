//! The key that hides recipients: one for each database, and nothing goes on without it.

use std::sync::Arc;
use std::time::Duration;

use k20_guardian::adapters::recipients::HiddenRecipients;
use k20_guardian::domain::limits::{Count, Counts, Kind, Reached};
use k20_guardian::domain::ports::Recipients;
use mycelvion_contract::Problem;
use mycelvion_service::local_installation::Installation;
use mycelvion_store::local_database::LocalDatabase;
use mycelvion_trust::keys::{Keys, provider};
use mycelvion_trust::local_kernel::KeyService;
use mycelvion_wire::Pseudonym;
use tokio::join;
use tokio::time::{advance, pause, resume};

use super::memory::{catalogue, connected, run};

const AGENT: &str = "a-01h2xcejqtf2nbrexx3vqjhp41";

/// A database, and K18.
struct Around {
    local: LocalDatabase,
    installation: Installation,
    service: KeyService,
}

impl Around {
    async fn start() -> Self {
        let local = LocalDatabase::new("k20").await.unwrap();
        // The first instance makes the tables.
        connected(&local).await;
        let installation = local.installation();
        Self {
            service: KeyService::start(&installation).await.unwrap(),
            installation,
            local,
        }
    }

    /// Returns what hides recipients in one instance of the guardian.
    async fn instance(&self) -> HiddenRecipients {
        let calls = provider(self.service.address()).unwrap();
        let calls = self.installation.client("k20", calls).await.unwrap();
        let keys = Arc::new(Keys::new(calls, catalogue()));
        HiddenRecipients::new(connected(&self.local).await, keys, catalogue())
    }
}

fn reached(kind: Kind, name: &str) -> Reached {
    Reached {
        kind,
        name: name.to_owned(),
        most: 2,
    }
}

/// Hides one recipient of an agent.
async fn hide(by: &HiddenRecipients, agent: &str, whom: &Reached) -> Result<Count, Problem> {
    let agent = Pseudonym::parse(agent).unwrap();
    let counts = by.hide(&agent, std::slice::from_ref(whom)).await?;
    assert!(counts.key.starts_with("sha256:"));
    assert_eq!(counts.each.len(), 1);
    Ok(counts.each[0])
}

#[tokio::test]
async fn all_instances_count_for_the_same_recipient() {
    let around = Around::start().await;
    let (one, other) = (around.instance().await, around.instance().await);
    let domain = reached(Kind::ExternalDomain, "example.com");
    // Both find no key and want to make it.
    let (first, second) = join!(hide(&one, AGENT, &domain), hide(&other, AGENT, &domain));
    let first = first.unwrap();
    assert_eq!(first, second.unwrap());
    assert_eq!((first.kind, first.most), (Kind::ExternalDomain, 2));
    let restarted = around.instance().await;
    assert_eq!(hide(&restarted, AGENT, &domain).await.unwrap(), first);
}

#[tokio::test]
async fn another_agent_domain_or_kind_counts_for_itself() {
    let around = Around::start().await;
    let hidden = around.instance().await;
    let domain = reached(Kind::ExternalDomain, "example.com");
    let first = hide(&hidden, AGENT, &domain).await.unwrap().index;
    let other_agent = "a-01h2xcejqtf2nbrexx3vqjhp42";
    let others = [
        (other_agent, domain),
        (AGENT, reached(Kind::ExternalDomain, "example.net")),
        (AGENT, reached(Kind::InternalAddress, "example.com")),
    ];
    for (agent, whom) in others {
        let other = hide(&hidden, agent, &whom).await.unwrap().index;
        assert_ne!(other, first, "{agent} {whom:?}");
    }
}

#[tokio::test]
async fn without_the_key_only_requests_that_reach_nobody_go_on() {
    let around = Around::start().await;
    around.service.fail(Some("halted.halt"));
    let hidden = around.instance().await;
    let agent = Pseudonym::parse(AGENT).unwrap();
    let nobody = hidden.hide(&agent, &[]).await.unwrap();
    assert_eq!(nobody, Counts::default());
    let domain = reached(Kind::ExternalDomain, "example.com");
    let refused = hide(&hidden, AGENT, &domain).await.unwrap_err();
    assert_eq!(refused.code(), "k20.halted.keys");
    assert!(hidden.failure().is_some());
    // For two seconds nobody asks K18 again.
    around.service.fail(None);
    let refused = hide(&hidden, AGENT, &domain).await.unwrap_err();
    assert_eq!(refused.code(), "k20.halted.keys");
    let restarted = around.instance().await;
    assert!(hide(&restarted, AGENT, &domain).await.is_ok());
    assert_eq!(restarted.failure(), None);
}

#[tokio::test]
async fn a_refusal_of_k18_halts_and_does_not_block() {
    let around = Around::start().await;
    around.service.fail(Some("forbidden.denied"));
    let hidden = around.instance().await;
    let domain = reached(Kind::ExternalDomain, "example.com");
    let refused = hide(&hidden, AGENT, &domain).await.unwrap_err();
    assert_eq!(refused.code(), "k20.halted.keys");
}

/// Lets time go by. What talks to K18 and the database does so in real time again afterwards.
async fn wait(seconds: u64) {
    pause();
    advance(Duration::from_secs(seconds)).await;
    resume();
}

#[tokio::test]
async fn the_open_key_is_renewed_after_a_minute_and_ends_after_five() {
    let around = Around::start().await;
    let hidden = around.instance().await;
    let domain = reached(Kind::ExternalDomain, "example.com");
    let first = hide(&hidden, AGENT, &domain).await.unwrap();

    around.service.fail(Some("halted.halt"));
    wait(50).await;
    assert_eq!(hide(&hidden, AGENT, &domain).await.unwrap(), first);
    assert_eq!(hidden.failure(), None, "nobody has asked K18 yet");
    wait(15).await;
    assert_eq!(hide(&hidden, AGENT, &domain).await.unwrap(), first);
    assert!(hidden.failure().is_some(), "K18 was asked again");
    wait(240).await;
    let refused = hide(&hidden, AGENT, &domain).await.unwrap_err();
    assert_eq!(refused.code(), "k20.halted.keys");

    around.service.fail(None);
    wait(3).await;
    assert_eq!(hide(&hidden, AGENT, &domain).await.unwrap(), first);
    assert_eq!(hidden.failure(), None);
}

#[tokio::test]
async fn a_key_that_has_gone_is_replaced_only_when_nothing_counts() {
    let around = Around::start().await;
    let domain = reached(Kind::ExternalDomain, "example.com");
    let first = hide(&around.instance().await, AGENT, &domain).await;
    let first = first.unwrap();
    let counted = "INSERT INTO sends (hidden, jti, key_name) SELECT '\\x01', 'a token', name
        FROM index_key";
    run(&around.local, counted).await;
    run(&around.local, "DELETE FROM index_key").await;
    let hidden = around.instance().await;
    let refused = hide(&hidden, AGENT, &domain).await.unwrap_err();
    assert_eq!(refused.code(), "k20.halted.keys");
    let session = around.local.open().await.unwrap();
    let keys = session.query_typed("SELECT name FROM index_key", &[]);
    assert!(
        keys.await.unwrap().is_empty(),
        "nobody has made another key"
    );

    run(&around.local, "DELETE FROM sends").await;
    let hidden = around.instance().await;
    let other = hide(&hidden, AGENT, &domain).await.unwrap();
    assert_ne!(other.index, first.index);
}
