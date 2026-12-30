//! The journal in the database (K18 LLD 4.6). Every instance has a chain of its own, which it holds
//! with a lock of the database for as long as its connection lives. So nobody else can go on with
//! the same chain, and an instance that starts again takes over the first one that is free.

use std::sync::Arc;

use mycelvion_callctx::Pending;
use mycelvion_contract::{Cause, with_causes};
use mycelvion_wire::{Hash, Timestamp};
use tokio::sync::{mpsc, oneshot};
use tokio_postgres::Row;
use tokio_postgres::types::Type;
use tracing::{info, warn};

use super::{Access, Parameter, Session, answered, refusal};
use crate::domain::Refusal;
use crate::domain::journal::{Chain, Journal, JournalRef, Record};

/// The records that wait at most. A server works on fewer requests at a time.
const QUEUE: usize = 1024;
/// The records that are written together at most.
const TOGETHER: usize = 256;

/// Takes a chain when nobody has it. The first number of the lock says what it is for.
const TAKE: &str = "SELECT pg_try_advisory_lock(0x6b31386a, $1)";

/// Without its lock a chain is free for the next connection.
const LEAVE: &str = "SELECT pg_advisory_unlock_all()";

const LAST: &str = "SELECT sequence, hash FROM journal WHERE instance = $1
    ORDER BY sequence DESC LIMIT 1";

const APPEND: &str = "INSERT INTO journal (instance, sequence, time, entry, hash)
    SELECT $1, * FROM unnest($2, $3, $4, $5)";

/// The entries of this instance. Those of requests that come together are written together.
pub struct Entries {
    orders: mpsc::Sender<Order>,
}

/// A record that has to be written, and who waits for it.
struct Order {
    record: Record,
    answer: oneshot::Sender<Result<JournalRef, Refusal>>,
}

impl Entries {
    /// Returns the journal and the part of the unit that writes it.
    pub fn new(access: Arc<Access>) -> (Self, impl Future<Output = Cause> + Send + 'static) {
        let (orders, waiting) = mpsc::channel(QUEUE);
        let writer = Writer { access, held: None };
        (Self { orders }, writer.run(waiting))
    }
}

impl Journal for Entries {
    fn write(&self, record: Record) -> Pending<'_, Result<JournalRef, Refusal>> {
        Box::pin(async move {
            let (answer, written) = oneshot::channel();
            let ended = || Refusal::Journal("nobody writes it any more".into());
            let sent = self.orders.send(Order { record, answer }).await;
            sent.map_err(|_| ended())?;
            written.await.map_err(|_| ended())?
        })
    }
}

/// Writes the records of all requests, one bundle after the other.
struct Writer {
    access: Arc<Access>,
    held: Option<Held>,
}

/// A chain and the connection whose lock holds it.
struct Held {
    session: Session,
    chain: Chain,
}

impl Writer {
    /// Writes until nobody can send a record any more.
    async fn run(mut self, mut waiting: mpsc::Receiver<Order>) -> Cause {
        let mut orders = Vec::new();
        while waiting.recv_many(&mut orders, TOGETHER).await > 0 {
            let parts = orders.drain(..).map(|order| (order.record, order.answer));
            let (records, answers): (Vec<_>, Vec<_>) = parts.unzip();
            let places = self.write(&records).await;
            if let Err(error) = &places {
                let error = with_causes(error);
                warn!(error, count = records.len(), "entries not written");
            }
            for (index, answer) in answers.into_iter().enumerate() {
                // A request that has ended meanwhile needs no answer.
                let _ = answer.send(share(&places, index));
            }
        }
        "nobody writes to the journal any more".into()
    }

    /// Appends records to the chain in one transaction. After a failure nobody knows whether they
    /// are there, so the chain is taken again and read before the next ones.
    async fn write(&mut self, records: &[Record]) -> Result<Vec<JournalRef>, Refusal> {
        let held = self.hold().await?;
        let mut chain = held.chain.clone();
        let instance = chain.instance().to_owned();
        let (mut sequences, mut times) = (Vec::new(), Vec::new());
        let (mut texts, mut places) = (Vec::new(), Vec::new());
        for record in records {
            let written = chain.append(record, Timestamp::now());
            let written = written.map_err(|error| Refusal::Defect(error.into()))?;
            let sequence = i64::try_from(written.sequence);
            sequences.push(sequence.map_err(|error| Refusal::Defect(error.into()))?);
            times.push(written.time.time());
            texts.push(written.text);
            places.push(JournalRef {
                instance: instance.clone(),
                sequence: written.sequence,
                hash: written.hash,
            });
        }
        let hashes: Vec<&str> = places.iter().map(|place| place.hash.as_str()).collect();
        let rows: [Parameter<'_>; 5] = [
            (&instance, Type::TEXT),
            (&sequences, Type::INT8_ARRAY),
            (&times, Type::TIMESTAMPTZ_ARRAY),
            (&texts, Type::TEXT_ARRAY),
            (&hashes, Type::TEXT_ARRAY),
        ];
        answered(held.session.execute_typed(APPEND, &rows)).await?;
        let session = held.session;
        self.held = Some(Held { session, chain });
        Ok(places)
    }

    /// Returns the chain that this instance holds, or takes one.
    async fn hold(&mut self) -> Result<Held, Refusal> {
        match self.held.take() {
            Some(held) if held.session.is_usable() => return Ok(held),
            Some(old) if !old.session.is_closed() => {
                answered(old.session.batch_execute(LEAVE)).await?;
            }
            _ => {}
        }
        let session = self.access.open().await?;
        let node = take(&session).await?;
        let instance = format!("k18-{node}");
        let named: [Parameter<'_>; 1] = [(&instance, Type::TEXT)];
        let last = answered(session.query_typed_opt(LAST, &named)).await?;
        let last = last.as_ref().map(end).transpose();
        let last = last.map_err(Refusal::Defect)?;
        let count = last.as_ref().map_or(0, |(sequence, _)| *sequence);
        info!(node, count, "goes on with a chain of entries");
        let chain = Chain::after(&instance, last);
        Ok(Held { session, chain })
    }
}

/// Takes the first chain that nobody has and returns its number.
async fn take(session: &Session) -> Result<i32, Refusal> {
    for number in 1_i32.. {
        let named: [Parameter<'_>; 1] = [(&number, Type::INT4)];
        let answer = answered(session.query_typed_one(TAKE, &named)).await?;
        if answer.try_get(0).map_err(refusal)? {
            return Ok(number);
        }
    }
    Err(Refusal::Defect(
        "every chain of the journal is taken".into(),
    ))
}

/// Reads the place and the hash of the last entry of a chain.
fn end(row: &Row) -> Result<(u64, Hash), Cause> {
    let sequence: i64 = row.try_get(0)?;
    let hash: &str = row.try_get(1)?;
    Ok((u64::try_from(sequence)?, Hash::parse(hash)?))
}

/// Returns the part of an outcome that belongs to one record. A failure is the same for all.
fn share(places: &Result<Vec<JournalRef>, Refusal>, index: usize) -> Result<JournalRef, Refusal> {
    match places {
        Ok(places) => {
            let place = places.get(index).cloned();
            place.ok_or_else(|| Refusal::Defect("fewer entries than records".into()))
        }
        Err(refusal @ Refusal::Defect(_)) => Err(Refusal::Defect(with_causes(refusal).into())),
        Err(refusal) => Err(Refusal::Journal(with_causes(refusal).into())),
    }
}
