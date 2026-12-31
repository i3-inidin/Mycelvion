//! What the detectors find: the cases of the corpus, and what goes beyond them.

use serde::Deserialize;
use serde_json::{Map, Value, json};

use super::{Content, Detector};

/// The cases that the detectors of K11 and these ones both have to pass.
const CORPUS: &str = include_str!("../../../tests/corpus/generated/k11.detector-corpus.v1.json");

#[derive(Deserialize)]
struct Corpus {
    content: Cases,
}

#[derive(Deserialize)]
struct Cases {
    domains: Vec<String>,
    cases: Vec<Case>,
}

#[derive(Deserialize)]
struct Case {
    name: String,
    #[serde(default)]
    recipients: Vec<String>,
    #[serde(default)]
    texts: Vec<String>,
    facts: Map<String, Value>,
}

/// Returns the facts about texts, as a rule sees them.
fn facts(texts: &[&str]) -> Value {
    let content = Content {
        texts: texts.iter().map(|&text| text.to_owned()).collect(),
        ..Content::default()
    };
    json!(Detector::new([]).facts(&content))
}

#[test]
fn the_facts_are_those_of_the_corpus() {
    let Corpus { content } = serde_json::from_str(CORPUS).unwrap();
    let detector = Detector::new(content.domains);
    for case in content.cases {
        let found = detector.facts(&Content {
            recipients: case.recipients.into_iter().collect(),
            texts: case.texts,
        });
        // What a case does not mention was not found.
        let mut expected = facts(&[]);
        for (kind, facts) in case.facts {
            if let Some(expected) = expected.get_mut(kind) {
                *expected = facts;
            }
        }
        assert_eq!(json!(found), expected, "{}", case.name);
    }
}

#[test]
fn an_account_number_is_found_however_it_is_dictated() {
    let texts = [
        "DE neun und achtzig siebenunddreissig null vier doppel null vierundvierzig null fuenf \
         zweiunddreißig null eins dreissig doppel null",
        "DE Eighty nine, thirty-seven, zero four, double zero, double four, zero five, \
         thirty two, zero one, thirty, double zero.",
    ];
    for text in texts {
        let expected = json!({"count": 1, "forms": ["words"]});
        assert_eq!(facts(&[text])["ibans"], expected, "{text}");
    }
}

#[test]
fn signs_that_are_far_apart_are_no_account_number() {
    let nothing = json!({"count": 0, "forms": []});
    let near = facts(&["DE89 (....) 370400440532013000"]);
    assert_ne!(near["ibans"], nothing);
    let far = facts(&["DE89 (.....) 370400440532013000"]);
    assert_eq!(far["ibans"], nothing);
}

#[test]
fn numbers_in_words_are_no_account_number_without_a_country() {
    // "Zero" ends like the code of Romania and "three" like that of Estonia.
    let texts = [
        "zero four zero one two three four five six seven eight nine ten eleven twelve thirteen",
        "three nine eight seven six five four three two one zero one two three four five six seven",
    ];
    for text in texts {
        assert_eq!(facts(&[text])["ibans"]["count"], 0, "{text}");
    }
}
