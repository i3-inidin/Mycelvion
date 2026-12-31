//! The only requests that can reach a tool with a REST interface (K20 LLD 2.1 and 5.1).

use std::collections::{BTreeSet, HashMap, HashSet};
use std::sync::Arc;

use http::Method;
use mycelvion_contract::percent::{decode, encode};
use mycelvion_wire::Area;
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};
use unicode_normalization::is_nfc;

use super::Contradiction;
use super::action_type::{ActionType, ActionTypes, Form};

/// What stands in a path for the target.
const TARGET: &str = "$target";

/// The largest whole number that every reader of JSON keeps (RFC 7493, 2.2).
const LARGEST: i64 = (1 << 53) - 1;

/// A target of the tool.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct Target {
    /// The name in task plans and action tokens, e.g. `erp:company-01`.
    pub name: String,
    /// What the tool calls it.
    pub resource: String,
    /// The area it belongs to; without one it is open to every area.
    pub area: Option<Area>,
}

/// A route as the operator describes it.
#[derive(Debug, Deserialize, Serialize)]
pub struct Description {
    /// The action type the request carries out.
    pub action: String,
    /// The HTTP method.
    pub method: String,
    /// The path below the address of the tool, with parameters in braces.
    pub path: String,
    /// The name of the target, when the path does not name one.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub target: Option<String>,
    /// The parameter that has to say the same as the resource of the target.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub place: Option<String>,
}

/// All routes to a tool.
pub struct Routes {
    routes: Vec<Route>,
    /// The targets by what the tool calls them.
    resources: HashMap<String, Arc<Target>>,
}

struct Route {
    action: Arc<ActionType>,
    method: Method,
    segments: Vec<Segment>,
    /// The target of a path that does not name one.
    target: Option<Arc<Target>>,
    place: Option<String>,
}

enum Segment {
    Fixed(String),
    Target,
    Parameter(String, Form),
}

/// What a path says.
pub struct Found {
    /// The type of the action.
    pub action: Arc<ActionType>,
    /// The target.
    pub target: Arc<Target>,
    /// The parameter that has to say the same as the resource of the target.
    pub place: Option<String>,
    /// The parameters in the path.
    pub values: Map<String, Value>,
}

impl Routes {
    /// Puts the routes together and checks that each request can only match one.
    ///
    /// # Errors
    ///
    /// Returns [`Contradiction`] with what does not fit.
    pub fn new(
        described: &[Description],
        types: &ActionTypes,
        targets: Vec<Target>,
    ) -> Result<Self, Contradiction> {
        let (mut names, mut resources) = (HashMap::new(), HashMap::new());
        for target in targets.into_iter().map(Arc::new) {
            let same_name = names.insert(target.name.clone(), Arc::clone(&target));
            let same_resource = resources.insert(target.resource.clone(), Arc::clone(&target));
            if same_name.is_some() || same_resource.is_some() {
                let reason = format!("target {} or its resource is there twice", target.name);
                return Err(Contradiction(reason));
            }
            if value(&encode(&target.resource)).is_none() {
                let reason = "its resource cannot be in a path (K20 LLD 2.1)";
                return Err(Contradiction(format!("target {}: {reason}", target.name)));
            }
        }
        let mut routes: Vec<Route> = Vec::with_capacity(described.len());
        for each in described {
            let route = Route::new(each, types, &names);
            let route = route.map_err(|reason| {
                let (method, path) = (&each.method, &each.path);
                Contradiction(format!("route {method} {path}: {reason}"))
            })?;
            if let Some(reason) = routes.iter().find_map(|other| other.conflict(&route)) {
                let (method, path) = (&each.method, &each.path);
                return Err(Contradiction(format!("route {method} {path}: {reason}")));
            }
            routes.push(route);
        }
        Ok(Self { routes, resources })
    }

    /// Returns what a path says that is still encoded, or `None` when no route takes it.
    #[must_use]
    pub fn find(&self, method: &Method, path: &str) -> Option<Found> {
        let segments: Vec<&str> = path.strip_prefix('/')?.split('/').collect();
        let mut routes = self.routes.iter().filter(|route| route.method == *method);
        routes.find_map(|route| route.read(&segments, &self.resources))
    }

    /// Returns the parameters that name a place and that no route compares with the target, each
    /// with its action type.
    #[must_use]
    pub fn unchecked_places(&self) -> BTreeSet<String> {
        let unchecked = self.routes.iter().filter_map(|route| {
            let place = route.action.place.as_ref();
            let place = place.filter(|name| route.place.as_ref() != Some(*name))?;
            Some(format!("{place} of {}", route.action.name))
        });
        unchecked.collect()
    }
}

impl Route {
    fn new(
        described: &Description,
        types: &ActionTypes,
        targets: &HashMap<String, Arc<Target>>,
    ) -> Result<Self, String> {
        let action = types.find(&described.action);
        let action = action.ok_or_else(|| format!("nobody knows {}", described.action))?;
        let path = described.path.trim_start_matches('/').split('/');
        let segments = path.map(|text| Segment::new(text, action));
        let segments: Vec<_> = segments.collect::<Result<_, _>>()?;
        let mut names = HashSet::new();
        if !segments.iter().all(|segment| segment.is_new(&mut names)) {
            return Err("a parameter or the target is there twice".to_owned());
        }
        let target = match (&described.target, names.contains(TARGET)) {
            (None, true) => None,
            (Some(name), false) => {
                let known = targets.get(name).cloned();
                Some(known.ok_or_else(|| format!("{name} is not among the targets"))?)
            }
            _ => return Err("either its path or its target has to name the target".to_owned()),
        };
        if let Some(name) = &described.place {
            let own = target.as_ref().map(|own| &own.name);
            let is_meant = |one: &&Arc<Target>| own.is_none_or(|name| *name == one.name);
            check_place(name, action, targets.values().filter(is_meant))?;
        }
        Ok(Self {
            method: described.method.parse().map_err(|_| "no method")?,
            action: Arc::clone(action),
            segments,
            target,
            place: described.place.clone(),
        })
    }

    /// Says why the document cannot have both routes. A sender chooses one by action and target, so
    /// with two of them it would have to guess.
    fn conflict(&self, other: &Self) -> Option<&'static str> {
        let same_action = self.action.name == other.action.name;
        let targets = self.target.as_ref().zip(other.target.as_ref());
        // A path that names the target is for all of them.
        let same_target = targets.is_none_or(|(one, two)| one.name == two.name);
        if self.overlaps(other) {
            Some("another route takes the same requests")
        } else if same_action && same_target {
            Some("another route is for the same action and target")
        } else {
            None
        }
    }

    /// Reports whether there can be a request that both routes take.
    fn overlaps(&self, other: &Self) -> bool {
        let mut pairs = self.segments.iter().zip(&other.segments);
        self.method == other.method
            && self.segments.len() == other.segments.len()
            && pairs.all(|pair| match pair {
                (Segment::Fixed(one), Segment::Fixed(two)) => one == two,
                _ => true,
            })
    }

    /// Reads the segments of a path, or returns `None` when they are not those of the route.
    fn read(&self, segments: &[&str], resources: &HashMap<String, Arc<Target>>) -> Option<Found> {
        if segments.len() != self.segments.len() {
            return None;
        }
        let (mut target, mut values) = (self.target.clone(), Map::new());
        for (segment, text) in self.segments.iter().zip(segments) {
            match segment {
                Segment::Fixed(expected) if expected == text => {}
                Segment::Fixed(_) => return None,
                Segment::Target => target = Some(Arc::clone(resources.get(&value(text)?)?)),
                Segment::Parameter(name, Form::Text) => {
                    values.insert(name.clone(), value(text)?.into());
                }
                Segment::Parameter(name, Form::Whole) => {
                    values.insert(name.clone(), whole(text)?.into());
                }
            }
        }
        Some(Found {
            action: Arc::clone(&self.action),
            target: target?,
            place: self.place.clone(),
            values,
        })
    }
}

impl Segment {
    fn new(text: &str, action: &ActionType) -> Result<Self, String> {
        let name = text
            .strip_prefix('{')
            .and_then(|rest| rest.strip_suffix('}'));
        let Some(name) = name else {
            return Ok(Self::Fixed(text.to_owned()));
        };
        if name == TARGET {
            return Ok(Self::Target);
        }
        let form = action.in_path(name);
        let reason = || format!("{name} is no parameter that is always there and fits into a path");
        Ok(Self::Parameter(name.to_owned(), form.ok_or_else(reason)?))
    }

    /// Reports whether the name of the segment is not among those before it.
    fn is_new<'a>(&'a self, names: &mut HashSet<&'a str>) -> bool {
        match self {
            Self::Fixed(_) => true,
            Self::Target => names.insert(TARGET),
            Self::Parameter(name, _) => names.insert(name),
        }
    }
}

/// Checks that a parameter can say the same as the resources of these targets.
fn check_place<'a>(
    name: &str,
    action: &ActionType,
    mut targets: impl Iterator<Item = &'a Arc<Target>>,
) -> Result<(), String> {
    if !action.always_has_text(name) {
        return Err(format!("its place {name} is no text that is always there"));
    }
    // K11 brings every parameter into this form, so another one would never be the same.
    match targets.find(|target| !is_nfc(&target.resource)) {
        Some(target) => Err(format!(
            "the resource of {} is not in Unicode NFC",
            target.name
        )),
        None => Ok(()),
    }
}

/// Reads a text in a path. Each has one spelling only, and none could lead a reader to another
/// path, also one that decodes it twice, that reads the decoded path again and ends it at a question
/// mark or a number sign, or that cuts off what follows a semicolon (RFC 3986, 3.3).
fn value(text: &str) -> Option<String> {
    let value = decode(text)?;
    let leads_away = |letter: char| r"/\%?#;".contains(letter) || letter.is_control();
    let is_plain = !matches!(value.as_str(), "" | "." | "..") && !value.contains(leads_away);
    (is_plain && encode(&value) == text).then_some(value)
}

/// Reads a whole number in a path, which has one spelling as well.
fn whole(text: &str) -> Option<i64> {
    let number: i64 = text.parse().ok()?;
    let is_exact = (-LARGEST..=LARGEST).contains(&number);
    (is_exact && number.to_string() == text).then_some(number)
}

#[cfg(test)]
mod tests;
