//! Strict and canonical JSON.

use std::fmt;

use serde::de::{DeserializeOwned, Deserializer, Error as _, MapAccess, SeqAccess, Visitor};
use serde::{Deserialize, Serialize};
use serde_json::{Map, Number, Value};

use crate::Malformed;

/// The largest size of a number that every JSON reader keeps exactly (RFC 7493, 2.2).
const EXACT: u64 = (1 << 53) - 1;

/// The same size as a double.
const LARGEST: f64 = 9_007_199_254_740_991.0;

/// The size below which ECMAScript writes a number with an exponent.
const MILLIONTH: f64 = 1e-6;

/// Reads a value from a JSON text. A member name that occurs twice in one object is refused,
/// because two readers could take different ones.
///
/// # Errors
///
/// Returns [`Malformed`] for a text that is not JSON or does not have the form of the type.
pub fn read<T: DeserializeOwned>(text: &[u8]) -> Result<T, Malformed> {
    let Strict(value) = serde_json::from_slice(text).map_err(|error| {
        let place = format!("line {}, column {}", error.line(), error.column());
        Malformed::because("JSON text", &place)
    })?;
    // The text of the error could quote the value, so it is left out.
    serde_json::from_value(value).map_err(|_| Malformed::new("JSON value"))
}

/// Returns the canonical form (RFC 8785) of a value, over which hashes and signatures are made.
///
/// # Errors
///
/// Returns [`Malformed`] for a number whose size is 2^53 or more. Not every reader keeps its value.
pub fn canonical<T: Serialize + ?Sized>(value: &T) -> Result<Vec<u8>, Malformed> {
    let value = serde_json::to_value(value).map_err(|_| Malformed::new("value to hash"))?;
    let mut text = String::new();
    write(&value, &mut text)?;
    Ok(text.into_bytes())
}

fn write(value: &Value, text: &mut String) -> Result<(), Malformed> {
    match value {
        Value::Object(members) => {
            let mut sorted: Vec<(&String, &Value)> = members.iter().collect();
            sorted.sort_by(|(left, _), (right, _)| left.encode_utf16().cmp(right.encode_utf16()));
            text.push('{');
            for (index, (name, member)) in sorted.into_iter().enumerate() {
                if index > 0 {
                    text.push(',');
                }
                text.push_str(&Value::from(name.as_str()).to_string());
                text.push(':');
                write(member, text)?;
            }
            text.push('}');
        }
        Value::Array(items) => {
            text.push('[');
            for (index, item) in items.iter().enumerate() {
                if index > 0 {
                    text.push(',');
                }
                write(item, text)?;
            }
            text.push(']');
        }
        Value::Number(number) => text.push_str(&digits(number)?),
        // `serde_json` writes texts as RFC 8785 asks: only what must be escaped, in lower case.
        Value::String(_) | Value::Bool(_) | Value::Null => text.push_str(&value.to_string()),
    }
    Ok(())
}

/// Writes a number as ECMAScript does (RFC 8785, 3.2.2.3): the fewest digits that are read back as
/// the same double. Rust has the same digits, but uses an exponent only when it is told to.
fn digits(number: &Number) -> Result<String, Malformed> {
    let too_large = || Malformed::because("number", "2^53 or more");
    if let Some(size) = number.as_u64().or(number.as_i64().map(i64::unsigned_abs)) {
        let is_exact = size <= EXACT;
        return is_exact.then(|| number.to_string()).ok_or_else(too_large);
    }
    let double = number.as_f64().filter(|double| double.abs() <= LARGEST);
    let double = double.ok_or_else(too_large)?;
    Ok(if double == 0.0 {
        // Minus zero is written like zero.
        "0".to_owned()
    } else if double.abs() < MILLIONTH {
        format!("{double:e}")
    } else {
        double.to_string()
    })
}

/// A JSON value whose objects have distinct member names.
struct Strict(Value);

impl<'de> Deserialize<'de> for Strict {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        deserializer.deserialize_any(StrictVisitor).map(Self)
    }
}

struct StrictVisitor;

impl<'de> Visitor<'de> for StrictVisitor {
    type Value = Value;

    fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str("a JSON value")
    }

    fn visit_unit<E>(self) -> Result<Value, E> {
        Ok(Value::Null)
    }

    fn visit_bool<E>(self, value: bool) -> Result<Value, E> {
        Ok(value.into())
    }

    fn visit_u64<E>(self, value: u64) -> Result<Value, E> {
        Ok(value.into())
    }

    fn visit_i64<E>(self, value: i64) -> Result<Value, E> {
        Ok(value.into())
    }

    fn visit_f64<E>(self, value: f64) -> Result<Value, E> {
        Ok(value.into())
    }

    fn visit_str<E>(self, value: &str) -> Result<Value, E> {
        Ok(value.into())
    }

    fn visit_seq<A: SeqAccess<'de>>(self, mut items: A) -> Result<Value, A::Error> {
        let mut array = Vec::new();
        while let Some(Strict(item)) = items.next_element()? {
            array.push(item);
        }
        Ok(Value::Array(array))
    }

    fn visit_map<A: MapAccess<'de>>(self, mut members: A) -> Result<Value, A::Error> {
        let mut object = Map::new();
        while let Some(name) = members.next_key::<String>()? {
            let Strict(value) = members.next_value()?;
            if object.insert(name, value).is_some() {
                return Err(A::Error::custom("a member name occurs twice"));
            }
        }
        Ok(Value::Object(object))
    }
}
