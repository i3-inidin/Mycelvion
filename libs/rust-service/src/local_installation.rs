//! An installation inside one process, so that tests can let components call each other over real
//! connections: one authority, components with their certificates, and providers that keep or break
//! their contract. The module exists only behind the feature `local-installation`, and the only
//! component it stands in for is the collector of K15.

mod collector;
mod reserved;
mod running;

use std::convert::Infallible;
use std::future::ready;
use std::pin::Pin;
use std::sync::Arc;
use std::task::{Context, Poll};

use bytes::Bytes;
use http::{Request, Response};
use http_body::{Body, Frame};
use hyper::body::Incoming;
use hyper::service::service_fn;
use hyper_util::rt::{TokioExecutor, TokioIo};
use hyper_util::server::conn::auto::Builder;
use mycelvion_callctx::Pending;
use mycelvion_contract::{Catalogue, Cause, Unusable};
use mycelvion_identity::local_ca::LocalAuthority;
use mycelvion_identity::{Acceptor, Identity, Name, Refusal};
use tokio::net::{TcpListener, TcpStream};
use tokio::sync::mpsc::{UnboundedReceiver, UnboundedSender, unbounded_channel};
use tokio_util::sync::{CancellationToken, DropGuard};

use crate::{Acceptors, Client, Provider, Server, listen};

pub use collector::Collector;
pub use reserved::Reserved;
pub use running::run_while;

/// The error codes that all components share.
const REASONS: &str = include_str!("generated/errors.reasons.v1.json");

/// Returns the shared error codes as the generated catalogue of a component, for units that a test
/// starts.
#[must_use]
pub fn generated_catalogue(component: &str) -> String {
    REASONS.replacen("errors.reasons.v1", &format!("{component}.errors.v1"), 1)
}

/// Returns the shared error codes as the catalogue of a component.
///
/// # Errors
///
/// Returns [`Unusable`] when the text is not the number of a component.
pub fn catalogue(component: &str) -> Result<Arc<Catalogue>, Unusable> {
    let generated = generated_catalogue(component);
    Ok(Arc::new(Catalogue::load(component, generated.as_bytes())?))
}

/// Components of one authority. Their servers end with it.
pub struct Installation {
    authority: Arc<LocalAuthority>,
    stop: CancellationToken,
    _end: DropGuard,
}

impl Installation {
    /// Creates an installation without components.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal`] when the key of the authority cannot be made.
    pub fn new() -> Result<Self, Refusal> {
        let authority = LocalAuthority::new("test", "https://k22.test")?;
        Ok(Self::of(authority))
    }

    /// Creates an installation without components whose authority exists already, because programs
    /// that outlive a single test have certificates of it.
    #[must_use]
    pub fn of(authority: Arc<LocalAuthority>) -> Self {
        let stop = CancellationToken::new();
        Self {
            authority,
            _end: stop.clone().drop_guard(),
            stop,
        }
    }

    /// Returns the authority of all certificates.
    #[must_use]
    pub fn authority(&self) -> &Arc<LocalAuthority> {
        &self.authority
    }

    /// Gives a component a certificate.
    ///
    /// # Errors
    ///
    /// Returns [`Refusal`] when the name is not that of a component.
    pub async fn identity(&self, component: &str) -> Result<Identity, Refusal> {
        self.authority.identity(component).await
    }

    /// Serves as a component and returns the address.
    ///
    /// # Errors
    ///
    /// Returns why the component cannot listen.
    pub async fn serve(&self, component: &str, server: Server) -> Result<String, Cause> {
        let acceptors = Acceptors::of(&self.identity(component).await?)?;
        let (listener, address) = open().await?;
        let server = Arc::new(server);
        tokio::spawn(listen(listener, acceptors, server, self.stop.clone()));
        Ok(address)
    }

    /// Answers every request with what the function returns, unchecked, to play a provider that
    /// breaks its contract or sends a stream. Returns the address.
    ///
    /// # Errors
    ///
    /// Returns why the component cannot listen.
    pub async fn play(
        &self,
        component: &str,
        answer: impl Fn(&Request<Incoming>) -> Response<Script> + Send + Sync + 'static,
    ) -> Result<String, Cause> {
        let answer = move |_: Option<&Name>, request: Request<Incoming>| -> Pending<'static, _> {
            Box::pin(ready(answer(&request)))
        };
        self.perform(component, Arc::new(answer)).await
    }

    /// Lets a component answer every request with what the function makes of it.
    async fn perform(&self, component: &str, answer: Arc<Play>) -> Result<String, Cause> {
        let acceptor = self.identity(component).await?.acceptor(true)?;
        let (listener, address) = open().await?;
        let stop = self.stop.clone();
        tokio::spawn(stop.clone().run_until_cancelled_owned(async move {
            while let Ok((stream, _)) = listener.accept().await {
                let work = answer_all(stream, acceptor.clone(), Arc::clone(&answer));
                tokio::spawn(stop.clone().run_until_cancelled_owned(work));
            }
        }));
        Ok(address)
    }

    /// Returns the client with which one component calls another.
    ///
    /// # Errors
    ///
    /// Returns why the caller cannot have one.
    pub async fn client(&self, component: &str, provider: Provider) -> Result<Client, Cause> {
        let identity = self.identity(component).await?;
        let transport = identity.transport(provider.workload())?;
        let number = component.split('-').next().unwrap_or(component);
        Ok(Client::new(provider, transport, catalogue(number)?))
    }
}

/// Listens on a free port and returns its address.
async fn open() -> Result<(TcpListener, String), Cause> {
    let listener = TcpListener::bind("127.0.0.1:0").await?;
    let address = format!("https://{}", listener.local_addr()?);
    Ok((listener, address))
}

/// Makes the answer to a request of a caller.
type Play =
    dyn Fn(Option<&Name>, Request<Incoming>) -> Pending<'static, Response<Script>> + Send + Sync;

/// Answers the requests of one connection.
async fn answer_all(stream: TcpStream, acceptor: Acceptor, answer: Arc<Play>) {
    // A caller that is refused sees it, and so does the test.
    let Ok((stream, caller)) = acceptor.accept(stream).await else {
        return;
    };
    let service = service_fn(|request| {
        let answer = answer(caller.as_ref(), request);
        async { Ok::<_, Infallible>(answer.await) }
    });
    let web = Builder::new(TokioExecutor::new());
    // How the connection ends is the caller's business.
    let _ = web.serve_connection(TokioIo::new(stream), service).await;
}

/// The body of a played answer.
pub struct Script {
    texts: UnboundedReceiver<String>,
    /// Kept by a body that never ends.
    _sender: Option<UnboundedSender<String>>,
}

impl Script {
    /// Sends a text and ends.
    #[must_use]
    pub fn of(text: &str) -> Self {
        Self {
            _sender: None,
            ..Self::silent_after(text)
        }
    }

    /// Sends a text and then nothing more, without an end.
    #[must_use]
    pub fn silent_after(text: &str) -> Self {
        let (sender, texts) = unbounded_channel();
        // The receiver is still there, so the text arrives.
        let _ = sender.send(text.to_owned());
        Self {
            texts,
            _sender: Some(sender),
        }
    }

    /// Sends texts as they come, and ends when nobody can send any more.
    #[must_use]
    pub fn of_all(texts: UnboundedReceiver<String>) -> Self {
        Self {
            texts,
            _sender: None,
        }
    }
}

impl Body for Script {
    type Data = Bytes;
    type Error = Infallible;

    fn poll_frame(
        mut self: Pin<&mut Self>,
        context: &mut Context<'_>,
    ) -> Poll<Option<Result<Frame<Bytes>, Infallible>>> {
        let next = self.texts.poll_recv(context);
        next.map(|text| text.map(|text| Ok(Frame::data(text.into()))))
    }
}
