//! Reads requests to a tool with a REST interface and rebuilds them (K20 LLD 2.1). The parameters
//! of an action are in a request once and in one way; what could be read in two ways is blocked.
//! What goes on to the tool is made of what was read, never of what came in.

use std::collections::{BTreeSet, HashSet};
use std::sync::Arc;

use http::header::{
    ACCEPT, ACCEPT_ENCODING, CONNECTION, CONTENT_LENGTH, CONTENT_TYPE, HOST, HeaderName, TE,
    TRANSFER_ENCODING, USER_AGENT,
};
use http::uri::PathAndQuery;
use http::{HeaderMap, HeaderValue, Method, Uri};
use mycelvion_wire::{Hash, canonical, read};
use serde_json::{Map, Value};

use super::Contradiction;
use super::action_type::ActionType;
use super::block::Block;
use super::parameters::Parameters;
use super::route::{Found, Routes, Target};

/// The largest body of a request.
pub const MAX_BODY: usize = 1 << 20;

/// The only type of content.
const JSON: &str = "application/json";

/// The parameter that names files. Their contents belong to the request, but not to its parameters
/// (K11 LLD 2.2).
const FILES: &str = "attachments";

/// The headers for which the guardian writes its own.
const OWN: [HeaderName; 9] = [
    ACCEPT,
    ACCEPT_ENCODING,
    CONNECTION,
    CONTENT_LENGTH,
    CONTENT_TYPE,
    HOST,
    TE,
    TRANSFER_ENCODING,
    USER_AGENT,
];

/// What is meant for the guardian and ends here, because it names people and agents by pseudonym.
const ENDS_HERE: [&str; 2] = ["traceparent", "tracestate"];

/// The start of the names of our own headers.
const MYCELVION: &str = "mycelvion-";

/// The headers that go on to the tool.
#[derive(Debug)]
pub struct Passing {
    /// Has the credential of the tool.
    pub credential: HeaderName,
    /// Has the idempotency key.
    pub idempotency: Option<HeaderName>,
    /// Has the ID of the action token.
    pub correlation: Option<HeaderName>,
}

/// Reads the requests to one tool.
pub struct Translator {
    routes: Routes,
    passing: Passing,
    /// The path of the tool's address, before every route.
    base: String,
}

/// A request as it came in.
#[derive(Clone, Copy)]
pub struct Arrived<'a> {
    /// The method.
    pub method: &'a Method,
    /// The path, still encoded, and the query.
    pub uri: &'a Uri,
    /// Every header.
    pub headers: &'a HeaderMap,
    /// The whole body.
    pub body: &'a [u8],
}

/// What a request asks for.
pub struct Asked {
    /// The type of the action.
    pub action: Arc<ActionType>,
    /// The target.
    pub target: Arc<Target>,
    /// The parameters.
    pub parameters: Parameters,
    /// The hashes of the contents beside the parameters.
    pub bodies: Vec<Hash>,
    /// The ID that the tool will keep. It has to be that of the action token.
    pub correlation: Option<HeaderValue>,
    /// The request that goes on when all checks have passed.
    pub onward: Onward,
}

/// The request to the tool.
#[derive(Debug, PartialEq)]
pub struct Onward {
    /// The method.
    pub method: Method,
    /// The path at the tool.
    pub path: PathAndQuery,
    /// The headers of the sender that the tool gets.
    pub headers: HeaderMap,
    /// The JSON text; a request without a body has none.
    pub body: Option<Vec<u8>>,
}

impl Translator {
    /// Makes a translator. The base is the path in the address of the tool, without a slash at its
    /// end.
    ///
    /// # Errors
    ///
    /// Returns [`Contradiction`] when a header cannot go on, or stands for two things.
    pub fn new(routes: Routes, passing: Passing, base: String) -> Result<Self, Contradiction> {
        let mut names = HashSet::new();
        let others = [&passing.idempotency, &passing.correlation];
        let others = others.into_iter().filter_map(Option::as_ref);
        for name in others.chain([&passing.credential]) {
            if ends_here(name) || !names.insert(name) {
                let reason = "cannot go on to the tool, or stands for two things";
                return Err(Contradiction(format!("the header {name} {reason}")));
            }
        }
        Ok(Self {
            routes,
            passing,
            base,
        })
    }

    /// Returns the parameters that name a place and that no route compares with the target.
    #[must_use]
    pub fn unchecked_places(&self) -> BTreeSet<String> {
        self.routes.unchecked_places()
    }

    /// Reads a request.
    ///
    /// # Errors
    ///
    /// Returns a [`Block`] when the guardian does not know the request, or when somebody could read
    /// it in another way.
    pub fn read(&self, arrived: Arrived<'_>) -> Result<Asked, Block> {
        if arrived.headers.contains_key(TRANSFER_ENCODING) {
            return Err(Block::unsupported("framing"));
        }
        if arrived.uri.query().is_some() {
            return Err(Block::unsupported("query"));
        }
        let path = arrived.uri.path();
        let found = self.routes.find(arrived.method, path);
        let found = found.ok_or_else(|| Block::unsupported("route"))?;
        let headers = self.headers(arrived.headers)?;
        let members = members(arrived)?;
        let body = match &members {
            Some(members) => Some(canonical(members).map_err(|error| not_exact(&error))?),
            None => None,
        };
        let parameters = parameters(&found, members.unwrap_or_default())?;
        let correlation = self.passing.correlation.as_ref();
        let onward = PathAndQuery::try_from(format!("{}{path}", self.base));
        Ok(Asked {
            correlation: correlation.and_then(|name| headers.get(name).cloned()),
            action: found.action,
            target: found.target,
            parameters,
            bodies: Vec::new(),
            onward: Onward {
                method: arrived.method.clone(),
                path: onward.map_err(|error| Block::unsupported("route").because(&error))?,
                headers,
                body,
            },
        })
    }

    /// Returns the headers that go on. One that nobody knows could mean something to the tool.
    fn headers(&self, arrived: &HeaderMap) -> Result<HeaderMap, Block> {
        let mut onward = HeaderMap::new();
        for name in arrived.keys() {
            if ends_here(name) {
                continue;
            }
            let mut values = arrived.get_all(name).iter();
            let (Some(value), None, true) = (values.next(), values.next(), self.passes(name))
            else {
                return Err(Block::unsupported("header").because(name));
            };
            let mut value = value.clone();
            value.set_sensitive(*name == self.passing.credential);
            onward.insert(name, value);
        }
        Ok(onward)
    }

    fn passes(&self, name: &HeaderName) -> bool {
        let Passing {
            credential,
            idempotency,
            correlation,
        } = &self.passing;
        name == credential
            || idempotency.as_ref() == Some(name)
            || correlation.as_ref() == Some(name)
    }
}

/// Reports whether a header is for the guardian, or whether the guardian writes its own.
fn ends_here(name: &HeaderName) -> bool {
    let text = name.as_str();
    text.starts_with(MYCELVION) || ENDS_HERE.contains(&text) || OWN.contains(name)
}

/// Reads the members of the body; only DELETE has none.
fn members(arrived: Arrived<'_>) -> Result<Option<Map<String, Value>>, Block> {
    if arrived.body.len() > MAX_BODY {
        return Err(Block::unsupported("size"));
    }
    let mut types = arrived.headers.get_all(CONTENT_TYPE).iter();
    if *arrived.method == Method::DELETE {
        let is_empty = arrived.body.is_empty() && types.next().is_none();
        return is_empty.then_some(None).ok_or(Block::unsupported("body"));
    }
    let (kind, second) = (types.next(), types.next());
    if kind.is_none_or(|kind| kind != JSON) || second.is_some() {
        return Err(Block::unsupported("media_type"));
    }
    let members = read(arrived.body);
    members
        .map(Some)
        .map_err(|error| Block::unsupported("body").because(&error))
}

/// Puts the parameters of path and body together and checks them against the action type.
fn parameters(found: &Found, mut members: Map<String, Value>) -> Result<Parameters, Block> {
    for (name, value) in &found.values {
        if members.insert(name.clone(), value.clone()).is_some() {
            let reason = format!("{name} is in the path and in the body");
            return Err(Block::unsupported("body").because(&reason));
        }
    }
    let parameters = Parameters::new(members).map_err(|error| not_exact(&error))?;
    let checked = found.action.check(parameters.text());
    checked.map_err(|fault| Block::unsupported("schema").because(&fault))?;
    let files = parameters.values().get(FILES).and_then(Value::as_array);
    if files.is_some_and(|files| !files.is_empty()) {
        return Err(Block::unsupported(FILES));
    }
    check_place(found, parameters.values())?;
    Ok(parameters)
}

/// Blocks a request in which a parameter does not name the target, because the tool could follow
/// either of them.
fn check_place(found: &Found, values: &Map<String, Value>) -> Result<(), Block> {
    let (target, action) = (&found.target, &found.action);
    let place = found.place.iter().map(|name| (name, &target.resource));
    let names = action.named_like_target.iter();
    let names = names.filter(|name| values.contains_key(name.as_str()));
    for (name, expected) in place.chain(names.map(|name| (name, &target.name))) {
        let said = values.get(name.as_str()).and_then(Value::as_str);
        if said != Some(expected.as_str()) {
            let reason = format!("{name} does not name the target");
            return Err(Block::unsupported("place").because(&reason));
        }
    }
    Ok(())
}

/// Blocks a number that not every reader keeps.
fn not_exact(error: &impl ToString) -> Block {
    Block::unsupported("body").because(error)
}

#[cfg(test)]
mod tests;
