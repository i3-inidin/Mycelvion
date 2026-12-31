//! What is in the content of a request (K20 LLD 3), as numbers and codes and never as a value that
//! was found. The detectors of K11 are a program of their own; what both have to find stands in
//! `contracts/k11-detector-corpus.yaml`.

mod account;
mod encoded;
mod money;
mod numeral;
mod page;
mod plain;

use std::collections::BTreeSet;

use serde::Serialize;

use account::Form;
use money::Amount;

/// How often a text can be hidden in Base64 in another one.
const LAYERS: u8 = 3;

/// What stands in the place of an account number for the other detectors: its parts are neither
/// amounts nor telephone numbers.
const TAKEN: char = '\u{fffc}';

/// What leaves with a request.
#[derive(Debug, Default)]
pub struct Content {
    /// The addresses it reaches, in lower case.
    pub recipients: BTreeSet<String>,
    /// Its texts, in the order of the action type.
    pub texts: Vec<String>,
}

/// What the detectors say about a content (`Facts` in `k11.rulebook.v1`).
#[derive(Debug, Serialize)]
pub struct Facts {
    recipients: Recipients,
    ibans: Accounts,
    amounts: Amounts,
}

/// Whom the request reaches.
#[derive(Debug, Serialize)]
struct Recipients {
    count: usize,
    /// Those in a domain of the organisation.
    internal: usize,
    /// The domains of the others.
    external_domains: BTreeSet<String>,
}

/// How many different account numbers there are, and how they are written.
#[derive(Debug, Serialize)]
struct Accounts {
    count: usize,
    forms: BTreeSet<Form>,
}

/// How many different amounts of money there are, and how much the largest one is.
#[derive(Debug, Serialize)]
struct Amounts {
    count: usize,
    /// In hundredths of its currency.
    largest_cents: u64,
}

/// Finds the facts for one organisation.
pub struct Detector {
    /// Its mail domains, in lower case and ASCII form.
    domains: BTreeSet<String>,
}

impl Detector {
    /// Takes the mail domains of the organisation. A subdomain is another domain.
    #[must_use]
    pub fn new(domains: impl IntoIterator<Item = String>) -> Self {
        Self {
            domains: domains.into_iter().collect(),
        }
    }

    /// Searches a content. Its texts are one text, because a reader puts together what stands half
    /// in the subject and half in the body. It is searched as it is and as a reader of a page sees
    /// it.
    #[must_use]
    pub fn facts(&self, content: &Content) -> Facts {
        let text = content.texts.join("\n");
        let mut found = Findings::default();
        found.search(&text);
        if let Some(seen) = page::seen(&text) {
            found.search(&seen);
        }
        let largest = found.amounts.last();
        Facts {
            recipients: self.recipients(&content.recipients),
            ibans: Accounts {
                count: found.accounts.len(),
                forms: found.forms,
            },
            amounts: Amounts {
                count: found.amounts.len(),
                largest_cents: largest.map_or(0, |amount| amount.hundredths),
            },
        }
    }

    fn recipients(&self, addresses: &BTreeSet<String>) -> Recipients {
        let domains = addresses.iter().filter_map(|each| each.rsplit('@').next());
        let (own, others): (Vec<_>, Vec<_>) =
            domains.partition(|domain| self.domains.contains(*domain));
        Recipients {
            count: addresses.len(),
            internal: own.len(),
            external_domains: others.into_iter().map(str::to_owned).collect(),
        }
    }
}

/// The values that were found. They never leave this module.
#[derive(Default)]
struct Findings {
    accounts: BTreeSet<String>,
    forms: BTreeSet<Form>,
    amounts: BTreeSet<Amount>,
}

impl Findings {
    fn search(&mut self, text: &str) {
        let mut signs = plain::signs(text);
        self.search_hidden(&signs, LAYERS);
        for found in account::find(&signs) {
            signs[found.place].fill(TAKEN);
            self.accounts.insert(found.number);
            self.forms.insert(found.form);
        }
        self.amounts.extend(money::find(&signs));
    }

    /// Searches what is hidden in a text for account numbers, and what is hidden in that.
    fn search_hidden(&mut self, signs: &[char], layers: u8) {
        for text in encoded::texts(signs) {
            let signs = plain::signs(&text);
            for found in account::find(&signs) {
                self.accounts.insert(found.number);
                self.forms.insert(Form::Base64);
            }
            if layers > 1 {
                self.search_hidden(&signs, layers - 1);
            }
        }
    }
}

#[cfg(test)]
mod tests;
