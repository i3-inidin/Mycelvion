//! The tokens that have reached the tool, in the guardian's own database (K20 LLD 2.5).

use std::sync::Arc;
use std::time::Duration;

use mycelvion_callctx::Pending;
use mycelvion_contract::{Catalogue, Cause, with_causes};
use mycelvion_store::{Database, Parameter, Step, Type};
use tokio::sync::watch;
use tokio::time::sleep;
use tracing::warn;

use crate::domain::block::{Block, Reason};
use crate::domain::ports::{Memory, Stop};
use crate::domain::token::{SKEW, Token};

/// The error of the unit when nobody can say whether a token was used.
pub const AWAY: &str = "halted.memory";

/// The steps of the schema in their order.
pub const STEPS: [Step; 1] = [(
    "0001_used_tokens.sql",
    include_str!("memory/0001_used_tokens.sql"),
)];

/// Adds a token that nobody has added before. The database knows nothing about tokens that were
/// issued before it began.
const USE: &str = "WITH memory AS (
        SELECT began <= to_timestamp($2) AS is_older FROM beginning),
    added AS (
        INSERT INTO used_tokens (jti, expires)
        SELECT $1, to_timestamp($3) FROM memory WHERE is_older
        ON CONFLICT DO NOTHING RETURNING jti)
    SELECT is_older, EXISTS (SELECT FROM added) FROM memory";

/// Forgets the tokens that have ended an hour ago.
const FORGET: &str = "DELETE FROM used_tokens WHERE expires < now() - interval '1 hour'";

/// The time between two rounds of forgetting, and after a round that has failed.
const ROUND: Duration = Duration::from_mins(10);
const AGAIN: Duration = Duration::from_secs(30);

/// Remembers which tokens have reached the tool. All instances of a guardian share the database.
pub struct UsedTokens {
    database: Arc<Database>,
    catalogue: Arc<Catalogue>,
    failure: watch::Sender<Option<String>>,
}

impl UsedTokens {
    /// Takes the database of the guardian, whose schema is current.
    #[must_use]
    pub fn new(database: Arc<Database>, catalogue: Arc<Catalogue>) -> Self {
        Self {
            database,
            catalogue,
            failure: watch::Sender::new(None),
        }
    }

    /// Adds a token, and reports whether it is new. An error means that nobody can say.
    async fn add(&self, token: &Token) -> Result<bool, Cause> {
        let claims = &token.claims;
        let values: [Parameter<'_>; 3] = [
            (&claims.id.as_str(), Type::TEXT),
            // The clocks of K19 and of the database may differ.
            (&claims.issued_at.saturating_sub(SKEW), Type::INT8),
            (&claims.expires, Type::INT8),
        ];
        let rows = self.database.query(USE, &values).await?;
        let row = rows.first().ok_or("the memory has no beginning")?;
        if !row.try_get::<_, bool>(0)? {
            return Err("the token is older than the memory".into());
        }
        Ok(row.try_get(1)?)
    }

    /// Forgets old tokens again and again. It never ends by itself.
    pub async fn forget(self: Arc<Self>) -> Cause {
        loop {
            let failure = self.database.execute(FORGET, &[]).await.err();
            let pause = if failure.is_some() { AGAIN } else { ROUND };
            let failure = failure.map(|fault| with_causes(&fault));
            let before = self.failure.send_replace(failure.clone());
            if let (Some(error), None) = (failure, before) {
                warn!(error, "used tokens are not forgotten");
            }
            sleep(pause).await;
        }
    }

    /// Tells why old tokens were not forgotten the last time, or nothing.
    #[must_use]
    pub fn failure(&self) -> Option<String> {
        self.failure.borrow().clone()
    }
}

impl Memory for UsedTokens {
    fn use_once<'a>(&'a self, token: &'a Token) -> Pending<'a, Result<(), Stop>> {
        Box::pin(async move {
            match self.add(token).await {
                Ok(true) => Ok(()),
                Ok(false) => Err(Block::new(Reason::TokenInvalid, "used").into()),
                Err(cause) => Err(self.catalogue.problem(AWAY).because(cause).into()),
            }
        })
    }
}
