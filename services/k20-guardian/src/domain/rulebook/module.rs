//! One rule in Rego, and how it is asked (K11 LLD 3.2). K11 checks what a module may do before
//! somebody can sign it, so here only its answer counts. The evaluator is another one than that of
//! K11, so a mistake in one of them does not let something pass in both.
//! `contracts/k11-rule-corpus.yaml` says what both have to answer.

#[cfg(test)]
mod tests;

use std::num::NonZeroU32;
use std::sync::Arc;
use std::time::Duration;

use regorus::utils::limits::ExecutionTimerConfig;
use regorus::{Engine, LimitError, Value};

use super::Question;

/// How long a module may take for one request, as in K11.
const LIMIT: Duration = Duration::from_millis(250);
/// What the evaluator calls the module in its errors.
const FILE: &str = "rule.rego";
/// Where every module lives.
const PACKAGE: &str = "data.rule";
/// With what a prohibition speaks.
const DENY: &str = "data.rule.deny";

/// Why a rule has no answer. The text is for administrators; it names a line of the rule and never
/// a value of the request.
#[derive(Debug, PartialEq, Eq, thiserror::Error)]
pub enum NoAnswer {
    /// The module is not what a prohibition has to be.
    #[error("the module cannot be read: {0}")]
    Unreadable(String),
    /// The module takes too long.
    #[error("the module takes longer than {} ms", LIMIT.as_millis())]
    TooLong,
    /// A function fails, or the rule has two answers at once. The line is missing where the
    /// evaluator does not name one.
    #[error("the module fails{}", .0.map(|line| format!(" in line {line}")).unwrap_or_default())]
    Failed(Option<u32>),
    /// The rule says something that is neither true nor false.
    #[error("the answer of the module is neither true nor false")]
    NoDecision,
    /// The request has no form in which a rule can be asked about it.
    #[error("no rule can be asked about the request")]
    NoQuestion,
}

/// What rules are asked about, in the form of the evaluator.
pub struct Input(Value);

impl Input {
    /// Takes over a question.
    ///
    /// # Errors
    ///
    /// Returns [`NoAnswer::NoQuestion`] when the evaluator has no form for a value in it. Without
    /// that value a rule about it would be silent.
    pub fn new(question: &Question<'_>) -> Result<Self, NoAnswer> {
        let form = serde_json::to_value(question).map_err(|_| NoAnswer::NoQuestion)?;
        match Value::from(form) {
            Value::Undefined => Err(NoAnswer::NoQuestion),
            form => Ok(Self(form)),
        }
    }
}

/// A prohibition that can be asked.
pub struct Module {
    /// The evaluator with everything it has to know about the module. A copy shares that.
    prepared: Engine,
}

impl Module {
    /// Reads a module.
    ///
    /// # Errors
    ///
    /// Returns [`NoAnswer::Unreadable`] for a module that is no Rego, lives in another package than
    /// `rule` or does not define `deny`.
    pub fn read(text: &str) -> Result<Self, NoAnswer> {
        let mut engine = Engine::new();
        // A function that fails would otherwise only make the rule silent.
        engine.set_strict_builtin_errors(true);
        // What a rule prints would otherwise be in the log, and with it a part of the request.
        engine.set_gather_prints(true);
        engine.set_execution_timer_config(ExecutionTimerConfig {
            limit: LIMIT,
            check_interval: NonZeroU32::MIN,
        });
        let package = engine
            .add_policy(FILE.to_owned(), text.to_owned())
            .map_err(|cause| unreadable(&cause.to_string()))?;
        if package != PACKAGE {
            return Err(NoAnswer::Unreadable("its package is not rule".to_owned()));
        }
        engine
            .compile_with_entrypoint(&Arc::from(DENY))
            .map_err(|cause| unreadable(&cause.to_string()))?;
        Ok(Self { prepared: engine })
    }

    /// Asks the rule whether it speaks.
    ///
    /// # Errors
    ///
    /// Returns [`NoAnswer`] when it neither speaks nor is silent.
    pub fn speaks(&self, input: &Input) -> Result<bool, NoAnswer> {
        let mut engine = self.prepared.clone();
        engine.set_input(input.0.clone());
        match engine.eval_rule(DENY.to_owned()) {
            Ok(Value::Bool(spoken)) => Ok(spoken),
            Ok(Value::Undefined) => Ok(false),
            Ok(_) => Err(NoAnswer::NoDecision),
            Err(cause) => Err(match cause.downcast_ref::<LimitError>() {
                Some(LimitError::TimeLimitExceeded { .. }) => NoAnswer::TooLong,
                _ => NoAnswer::Failed(line(&cause.to_string())),
            }),
        }
    }
}

/// Explains why a module cannot be read. Such an error only knows the module and no request.
fn unreadable(cause: &str) -> NoAnswer {
    let reason = cause.lines().last().unwrap_or_default();
    let reason = reason.strip_prefix("error: ").unwrap_or(reason);
    NoAnswer::Unreadable(match line(cause) {
        Some(line) => format!("line {line}: {reason}"),
        None => reason.to_owned(),
    })
}

/// Returns the line of the module that an error of the evaluator is about.
fn line(cause: &str) -> Option<u32> {
    let (_, place) = cause.split_once(&format!("{FILE}:"))?;
    place.split(':').next()?.parse().ok()
}
