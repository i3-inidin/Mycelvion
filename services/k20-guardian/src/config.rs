//! The settings of the unit besides those that every unit has, and the document in which the
//! operator configures the guardian (`k20.configuration.v1`, K20 LLD 5.1).

use std::collections::BTreeMap;

use http::{HeaderName, Uri};
use mycelvion_contract::{Cause, Contract};
use mycelvion_service::Settings;
use mycelvion_store::SignIn;
use serde::Deserialize;

use crate::domain::action_type::{self, ActionTypes};
use crate::domain::limits::Limits;
use crate::domain::rest::{Passing, Translator};
use crate::domain::route::{self, Routes, Target};
use crate::domain::token::Tool;

/// The generated contract of the document.
const CONTRACT: &[u8] = include_bytes!("config/generated/k20.configuration.v1.json");

/// Where the unit takes the requests to the tool when nothing else is set.
const LISTEN: &str = ":8444";

/// The settings of the unit.
pub struct Config {
    /// The text of the document.
    pub document: Vec<u8>,
    /// Where the unit takes the requests to the tool.
    pub listen: String,
    /// Where K11 is.
    pub rulebook: String,
    /// Where K19 is.
    pub ledger: String,
    /// The database of the guardian.
    pub database: SignIn,
}

impl Config {
    /// Reads the settings. Their faults are in the settings afterwards.
    pub fn read(settings: &mut Settings) -> Self {
        Self {
            document: settings.file("CONFIGURATION_FILE"),
            listen: settings
                .optional("TOOL_LISTEN")
                .unwrap_or_else(|| LISTEN.to_owned()),
            rulebook: settings.address("K11_ADDRESS"),
            ledger: settings.address("K19_ADDRESS"),
            database: SignIn::read(settings),
        }
    }
}

/// What the operator has decided for one guardian. Members that are not here are defaults of the
/// contract.
#[derive(Debug, Deserialize)]
pub struct Document {
    /// The tool behind the guardian.
    pub tool: Tool,
    /// The mail domains of the organisation.
    pub domains: Vec<String>,
    /// The units that may send to it, by the names in their certificates.
    pub senders: Vec<String>,
    /// What the tool calls its targets.
    #[serde(default)]
    pub targets: Vec<Target>,
    /// Action types from the packages of the installation.
    #[serde(default)]
    pub types: BTreeMap<String, action_type::Description>,
    /// How often an agent may send to the same recipient.
    #[serde(default)]
    pub limits: Limits,
    /// The way to a tool with a REST interface.
    pub rest: Rest,
}

/// The way to a tool with a REST interface.
#[derive(Debug, Deserialize)]
pub struct Rest {
    /// The base address of the tool.
    pub address: String,
    /// The certificates of the authorities that may vouch for the tool, in PEM.
    pub trust_anchor: String,
    /// Whether a key exchange without a post-quantum part is allowed.
    #[serde(default)]
    pub classical_tls: bool,
    /// The header with the credential of the tool.
    #[serde(default = "authorization")]
    pub credential_header: String,
    /// The header in which the tool takes an idempotency key.
    pub idempotency_header: Option<String>,
    /// The header in which the tool keeps the ID of the action token.
    pub correlation_header: Option<String>,
    /// How long the guardian waits for an answer.
    #[serde(default = "half_a_minute")]
    pub answer_seconds: u64,
    /// The only requests that can reach the tool.
    pub routes: Vec<route::Description>,
}

fn authorization() -> String {
    "Authorization".to_owned()
}

fn half_a_minute() -> u64 {
    30
}

impl Document {
    /// Reads a document and checks it against its contract.
    ///
    /// # Errors
    ///
    /// Returns what does not match the contract; it names members, never their values.
    pub fn read(text: &[u8]) -> Result<Self, Cause> {
        let contract = Contract::load(CONTRACT)?;
        let checked = contract.check_document(text);
        checked.map_err(|fault| format!("the configuration of the guardian: {fault}"))?;
        let document = mycelvion_wire::read(text)?;
        Ok(document)
    }

    /// Returns the action types from packages to which the limits do not apply, because nobody says
    /// which of their parameters are recipients.
    #[must_use]
    pub fn without_limits(&self) -> Vec<&str> {
        let types = self.types.iter();
        let types = types.filter(|(_, description)| description.recipients.is_empty());
        types.map(|(name, _)| name.as_str()).collect()
    }

    /// Returns the parameters that name a place inside the target, each with its action type.
    /// Nobody compares them with the target.
    #[must_use]
    pub fn places_inside(&self) -> Vec<String> {
        let inside = self.rest.routes.iter().filter_map(|route| {
            let place = route.place_inside.as_ref()?;
            Some(format!("{place} of {}", route.action))
        });
        inside.collect()
    }

    /// Returns the translator for the requests to the tool.
    ///
    /// # Errors
    ///
    /// Returns what contradicts itself in the document.
    pub fn translator(&self) -> Result<Translator, Cause> {
        let types = ActionTypes::new(self.types.clone())?;
        let routes = Routes::new(&self.rest.routes, &types, self.targets.clone())?;
        let name = |text: &String| HeaderName::from_bytes(text.as_bytes());
        let passing = Passing {
            credential: name(&self.rest.credential_header)?,
            idempotency: self
                .rest
                .idempotency_header
                .as_ref()
                .map(name)
                .transpose()?,
            correlation: self
                .rest
                .correlation_header
                .as_ref()
                .map(name)
                .transpose()?,
        };
        let address: Uri = self.rest.address.parse()?;
        let base = address.path().trim_end_matches('/').to_owned();
        Ok(Translator::new(routes, passing, base)?)
    }
}

#[cfg(test)]
mod tests {
    use serde_json::{Value, json};

    use super::{Document, LISTEN, Limits};

    /// The document of the test installation.
    const DOCUMENT: &str = include_str!("../tests/configuration.json");

    /// Reads the document after a change of one member, which a JSON pointer names.
    fn changed(place: &str, value: Value) -> Result<Document, String> {
        let mut document: Value = serde_json::from_str(DOCUMENT).unwrap();
        *document.pointer_mut(place).unwrap() = value;
        Document::read(document.to_string().as_bytes()).map_err(|error| error.to_string())
    }

    /// The installation opens the way of the senders by what the description says.
    #[test]
    fn the_description_says_where_the_senders_come_and_who_they_are() {
        let unit: Value = serde_json::from_str(include_str!("../unit.json")).unwrap();
        let senders = &unit["senders"];
        assert_eq!(LISTEN, format!(":{}", senders["port"]));
        let document: Value = serde_json::from_str(DOCUMENT).unwrap();
        let read = Document::read(DOCUMENT.as_bytes()).unwrap();
        let named_in = senders["named_in"].as_str().unwrap();
        assert_eq!(document[named_in], json!(read.senders));
    }

    #[test]
    fn what_is_not_said_has_the_value_of_the_contract() {
        let document = Document::read(DOCUMENT.as_bytes()).unwrap();
        assert_eq!(document.tool.id, "erp-payments");
        assert_eq!(document.rest.credential_header, "Authorization");
        assert_eq!(document.rest.answer_seconds, 30);
        assert!(!document.rest.classical_tls);
        assert_eq!(document.limits, Limits::default());
    }

    #[test]
    fn a_limit_has_a_number_that_somebody_has_chosen() {
        let read = |limits: Value| {
            let mut document: Value = serde_json::from_str(DOCUMENT).unwrap();
            document["limits"] = limits;
            let document = Document::read(document.to_string().as_bytes());
            document.map(|document| document.limits)
        };
        let changed = read(json!({"external_domain": 5, "hours": 48})).unwrap();
        let expected = Limits {
            hours: 48,
            external_domain: 5,
            internal_address: 2,
        };
        assert_eq!(changed, expected);
        for wrong in [
            json!({"external_domain": 0}),
            json!({"internal_address": 1001}),
            json!({"hours": 0}),
            json!({"hours": 169}),
            json!({"external_domains": 5}),
            json!(null),
        ] {
            assert!(read(wrong.clone()).is_err(), "{wrong}");
        }
    }

    #[test]
    fn it_is_known_which_types_have_no_limits() {
        let mut document: Value = serde_json::from_str(DOCUMENT).unwrap();
        let parameters = json!({
            "type": "object", "properties": {}, "additionalProperties": false,
        });
        let kind = json!({"mode": "write", "parameters": parameters});
        document["types"] = json!({"chat.post": kind});
        let read = |document: &Value| Document::read(document.to_string().as_bytes());
        assert_eq!(read(&document).unwrap().without_limits(), ["chat.post"]);
        document["types"]["chat.post"]["recipients"] = json!(["to"]);
        assert!(read(&document).is_err(), "nobody may think that it counts");
    }

    #[test]
    fn a_document_that_does_not_match_its_contract_is_refused() {
        let cases = [
            ("/domains/0", json!("Example.org")),
            ("/domains/0", json!("example")),
            ("/senders", json!([])),
            ("/senders/0", json!("k06-controller")),
            ("/targets/0/resource", json!("../company-02")),
            ("/rest/address", json!("http://erp.example.org")),
            ("/rest/address", json!("https://erp.example.org/")),
            ("/rest/trust_anchor", json!("none")),
            ("/rest/routes", json!([])),
            ("/rest/routes/0/method", json!("GET")),
            ("/rest/routes/0/path", json!("/companies/../payments")),
            ("/rest/routes/0/path", json!("/payments?all=true")),
            ("/tool/versions/0", json!("latest")),
        ];
        for (place, value) in cases {
            let fault = changed(place, value.clone()).unwrap_err();
            assert!(fault.contains(place), "{place} = {value}: {fault}");
        }
    }

    #[test]
    fn a_member_that_nobody_knows_is_refused() {
        let mut document: Value = serde_json::from_str(DOCUMENT).unwrap();
        document["rest"]["credential"] = json!("stored-here");
        let fault = Document::read(document.to_string().as_bytes()).unwrap_err();
        assert!(fault.to_string().contains("/rest has unknown fields"));
        assert!(!fault.to_string().contains("stored-here"));
    }
}
