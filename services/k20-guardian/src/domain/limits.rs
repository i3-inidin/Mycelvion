//! How often an agent may send to the same recipient (K20 LLD 2, step 6). Here is what a request
//! counts for; the memory of the guardian counts it together with the mark on the token.

use std::collections::BTreeSet;

use mycelvion_wire::Pseudonym;
use serde::Deserialize;

use super::action_type::ActionType;
use super::parameters::Parameters;

/// The mail domains of the organisation, in lower case and ASCII form.
#[derive(Debug, Default)]
pub struct Domains(BTreeSet<String>);

/// What the operator allows. What the document does not say has the value of the contract.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Deserialize)]
#[serde(default)]
pub struct Limits {
    /// The time for which a request counts, in hours.
    pub hours: i32,
    /// How many requests of one agent may reach the same external domain in this time.
    pub external_domain: u32,
    /// How many requests of one agent may reach the same internal address in this time.
    pub internal_address: u32,
}

impl Default for Limits {
    fn default() -> Self {
        Self {
            hours: 24,
            external_domain: 2,
            internal_address: 2,
        }
    }
}

/// What is counted. The order is that in which a request learns of a limit.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Kind {
    /// A mail domain of somebody else.
    ExternalDomain,
    /// An address in a domain of the organisation.
    InternalAddress,
}

impl Kind {
    /// Returns the word for it in the evidence chain (K20 LLD 2.4).
    #[must_use]
    pub fn word(self) -> &'static str {
        match self {
            Self::ExternalDomain => "external_domain",
            Self::InternalAddress => "internal_address",
        }
    }
}

/// One domain or address that a request reaches.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Reached {
    /// What it is.
    pub kind: Kind,
    /// The domain or the address.
    pub name: String,
    /// How many requests of one agent may reach it.
    pub most: u32,
}

/// The same, as the database of the guardian may see it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Count {
    /// What it is.
    pub kind: Kind,
    /// Stands for the agent together with the domain or address, and shows neither.
    pub index: [u8; 32],
    /// How many requests of the agent may reach it.
    pub most: u32,
}

/// Everything for which one request counts.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct Counts {
    /// The name of the key with which the indexes are made. Indexes of different keys cannot be
    /// compared.
    pub key: String,
    /// What is counted. Empty when the request reaches nobody by address.
    pub each: Vec<Count>,
}

/// Knows for what a request counts.
pub struct Allowance {
    limits: Limits,
    domains: Domains,
}

impl Domains {
    /// Takes the domains. A subdomain is another domain.
    #[must_use]
    pub fn new(domains: impl IntoIterator<Item = String>) -> Self {
        Self(domains.into_iter().collect())
    }

    /// Returns the addresses in these domains, and the domains of the others.
    #[must_use]
    pub fn split<'a>(
        &self,
        addresses: &'a BTreeSet<String>,
    ) -> (BTreeSet<&'a str>, BTreeSet<&'a str>) {
        let (mut internal, mut external) = (BTreeSet::new(), BTreeSet::new());
        for address in addresses {
            let domain = address.rsplit('@').next().unwrap_or(address);
            if self.0.contains(domain) {
                internal.insert(address.as_str());
            } else {
                external.insert(domain);
            }
        }
        (internal, external)
    }
}

impl Allowance {
    /// Takes what the operator has decided.
    #[must_use]
    pub fn new(limits: Limits, domains: Domains) -> Self {
        Self { limits, domains }
    }

    /// Returns everything for which a request counts once, whether it names a recipient once or in
    /// several places. An action that reaches nobody by address counts for nothing.
    #[must_use]
    pub fn reached(&self, action: &ActionType, parameters: &Parameters) -> Vec<Reached> {
        let addresses = action.recipients(parameters);
        let (internal, external) = self.domains.split(&addresses);
        let internal: BTreeSet<_> = internal.into_iter().map(mailbox).collect();
        let external = external.into_iter().map(|domain| Reached {
            kind: Kind::ExternalDomain,
            name: domain.to_owned(),
            most: self.limits.external_domain,
        });
        let internal = internal.into_iter().map(|name| Reached {
            kind: Kind::InternalAddress,
            name,
            most: self.limits.internal_address,
        });
        external.chain(internal).collect()
    }
}

/// Returns an address without what its owner has added after a `+`: many servers deliver all of
/// these to one mailbox.
fn mailbox(address: &str) -> String {
    let (local, domain) = address.rsplit_once('@').unwrap_or((address, ""));
    let owner = local.split('+').next().unwrap_or(local);
    format!("{owner}@{domain}")
}

impl Reached {
    /// Returns the text that stands for the domain or address together with who sends.
    #[must_use]
    pub fn by(&self, sender: &Pseudonym) -> String {
        // A pseudonym has no space in it, so nobody else has the same text.
        format!("{sender} {}", self.name)
    }
}

#[cfg(test)]
mod tests {
    use serde_json::{Value, json};

    use super::{Allowance, Domains, Kind, Limits, Reached};
    use crate::domain::action_type::ActionTypes;
    use crate::domain::parameters::Parameters;

    /// Returns what a request of a type counts for.
    fn reached(action: &str, parameters: &Value) -> Vec<Reached> {
        let types = ActionTypes::new([].into()).unwrap();
        let limits = Limits {
            external_domain: 3,
            internal_address: 5,
            ..Limits::default()
        };
        let domains = Domains::new(["example.org".to_owned()]);
        let parameters = parameters.as_object().unwrap().clone();
        let parameters = Parameters::new(parameters).unwrap();
        let action = types.find(action).unwrap();
        Allowance::new(limits, domains).reached(action, &parameters)
    }

    fn external(name: &str) -> Reached {
        Reached {
            kind: Kind::ExternalDomain,
            name: name.to_owned(),
            most: 3,
        }
    }

    fn internal(name: &str) -> Reached {
        Reached {
            kind: Kind::InternalAddress,
            name: name.to_owned(),
            most: 5,
        }
    }

    #[test]
    fn a_mail_counts_once_for_every_domain_outside_and_every_address_inside() {
        let mail = json!({
            "to": ["Ada@Example.org", "carl@example.com", "dora@EXAMPLE.com"],
            "cc": ["ada+1@example.org", "bob+2+3@example.org", "eve+4@hr.example.org"],
            "subject": "s", "body": "to zoe@example.net",
        });
        let expected = [
            external("example.com"),
            external("hr.example.org"),
            internal("ada@example.org"),
            internal("bob@example.org"),
        ];
        assert_eq!(reached("mail.send", &mail), expected);
    }

    #[test]
    fn every_type_with_recipients_counts_and_others_do_not() {
        let meeting = json!({"attendees": ["ada@example.org"]});
        let expected = [internal("ada@example.org")];
        assert_eq!(reached("calendar.write", &meeting), expected);
        let payment = json!({"creditor": "ada@example.org"});
        assert_eq!(reached("payment.create", &payment), []);
    }

    #[test]
    fn the_numbers_of_the_design_count_when_nothing_else_is_said() {
        let limits: Limits = serde_json::from_value(json!({})).unwrap();
        let numbers = [
            i64::from(limits.hours),
            limits.external_domain.into(),
            limits.internal_address.into(),
        ];
        assert_eq!(numbers, [24, 2, 2]);
    }
}
