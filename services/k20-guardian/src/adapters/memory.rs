//! The tokens that have reached the tool and what counts for the limits, in the guardian's own
//! database (K20 LLD 2.5).

use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::Pending;
use mycelvion_contract::{Catalogue, Cause, with_causes};
use mycelvion_store::{Database, Fault, Parameter, Step, Type};
use tokio::sync::watch;
use tokio::time::sleep;
use tracing::warn;

use crate::domain::block::{Block, Reason};
use crate::domain::limits::Count;
use crate::domain::ports::{Memory, Stop};
use crate::domain::token::{SKEW, Token};

/// The error of the unit when nobody can say whether a token was used.
pub const AWAY: &str = "halted.memory";

/// The steps of the schema in their order.
pub const STEPS: [Step; 2] = [
    (
        "0001_used_tokens.sql",
        include_str!("memory/0001_used_tokens.sql"),
    ),
    ("0002_sends.sql", include_str!("memory/0002_sends.sql")),
];

/// Adds a token that nobody has added before and counts its request, in one statement. The database
/// knows nothing about tokens that were issued before it began.
const USE: &str = "SELECT use_token(
    $1, to_timestamp($2), to_timestamp($3), $4, $5, $6, make_interval(hours => $7))";

/// Forgets the tokens that have ended an hour ago, and what does not count any more.
const FORGET: &str = "DELETE FROM used_tokens WHERE expires < now() - interval '1 hour'";
const FORGET_SENDS: &str = "DELETE FROM sends WHERE sent < now() - make_interval(hours => $1)";

/// The time between two rounds of forgetting, and after a round that has failed.
const ROUND: Duration = Duration::from_mins(10);
const AGAIN: Duration = Duration::from_secs(30);

/// Remembers which tokens have reached the tool, and how often agents have sent to whom. All
/// instances of a guardian share the database.
pub struct UsedTokens {
    database: Arc<Database>,
    catalogue: Arc<Catalogue>,
    /// For how many hours a request counts.
    hours: i32,
    failure: watch::Sender<Option<String>>,
}

impl UsedTokens {
    /// Takes the database of the guardian, whose schema is current.
    #[must_use]
    pub fn new(database: Arc<Database>, catalogue: Arc<Catalogue>, hours: i32) -> Self {
        Self {
            database,
            catalogue,
            hours,
            failure: watch::Sender::new(None),
        }
    }

    /// Adds a token and counts its request, or returns why not. An error means that nobody can say.
    async fn add(&self, token: &Token, counts: &[Count]) -> Result<Option<Block>, Cause> {
        let claims = &token.claims;
        let indexes: Vec<_> = counts.iter().map(|count| count.index.as_slice()).collect();
        let kinds: Vec<_> = counts.iter().map(|count| count.kind.word()).collect();
        let limits: Vec<_> = counts.iter().map(|count| i64::from(count.most)).collect();
        let values: [Parameter<'_>; 7] = [
            (&claims.id.as_str(), Type::TEXT),
            // The clocks of K19 and of the database may differ.
            (&claims.issued_at.saturating_sub(SKEW), Type::INT8),
            (&claims.expires, Type::INT8),
            (&indexes, Type::BYTEA_ARRAY),
            (&kinds, Type::TEXT_ARRAY),
            (&limits, Type::INT8_ARRAY),
            (&self.hours, Type::INT4),
        ];
        let rows = self.database.query(USE, &values).await?;
        let row = rows.first().ok_or("the memory has said nothing")?;
        let said: &str = row.try_get(0)?;
        match said {
            "new" => Ok(None),
            "used" => Ok(Some(Block::new(Reason::TokenInvalid, "used"))),
            "unknown" => Err("the token is older than the memory".into()),
            other => {
                let kind = kinds.iter().copied().find(|kind| *kind == other);
                let kind = kind.ok_or_else(|| format!("the memory has said {other}"))?;
                Ok(Some(Block::new(Reason::Limit, kind)))
            }
        }
    }

    /// Forgets once what nobody needs any more.
    async fn forget_once(&self) -> Result<(), Fault> {
        self.database.execute(FORGET, &[]).await?;
        let hours: [Parameter<'_>; 1] = [(&self.hours, Type::INT4)];
        self.database.execute(FORGET_SENDS, &hours).await?;
        Ok(())
    }

    /// Forgets old tokens and counts again and again. It never ends by itself.
    pub async fn forget(self: Arc<Self>) -> Cause {
        loop {
            let failure = self.forget_once().await.err();
            let pause = if failure.is_some() { AGAIN } else { ROUND };
            let failure = failure.map(|fault| with_causes(&fault));
            let before = self.failure.send_replace(failure.clone());
            if let (Some(error), None) = (failure, before) {
                warn!(error, "used tokens and counts are not forgotten");
            }
            sleep(pause).await;
        }
    }

    /// Tells why nothing was forgotten the last time, or nothing.
    #[must_use]
    pub fn failure(&self) -> Option<String> {
        self.failure.borrow().clone()
    }
}

impl Memory for UsedTokens {
    fn use_once<'a>(
        &'a self,
        token: &'a Token,
        counts: &'a [Count],
    ) -> Pending<'a, Result<(), Stop>> {
        Box::pin(async move {
            match self.add(token, counts).await {
                Ok(None) => Ok(()),
                Ok(Some(block)) => Err(block.into()),
                Err(cause) => Err(self.catalogue.problem(AWAY).because(cause).into()),
            }
        })
    }
}
