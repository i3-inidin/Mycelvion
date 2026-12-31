//! How often a component may use the keys of a purpose (K18 LLD 4.3), counted at each instance.

use std::collections::HashMap;
use std::sync::{Mutex, PoisonError};
use std::time::{Duration, Instant};

const SECOND: Duration = Duration::from_secs(1);

/// Counts the uses of every component and purpose. What a second allows may be used at once; then
/// each use has to wait until there is room again.
#[derive(Default)]
pub struct Rates {
    /// The time at which everything that was used so far would have been used at an even pace.
    paid_until: Mutex<HashMap<(String, String), Instant>>,
}

impl Rates {
    /// Counts one use, or reports `false` when it would be one too many. A refused use does not
    /// count.
    pub fn take(&self, caller: &str, purpose: &str, max_per_second: u32, now: Instant) -> bool {
        let pace = SECOND / max_per_second.max(1);
        let mut times = self
            .paid_until
            .lock()
            .unwrap_or_else(PoisonError::into_inner);
        let user = (caller.to_owned(), purpose.to_owned());
        let paid_until = times.entry(user).or_insert(now);
        let next = now.max(*paid_until) + pace;
        let has_room = next - now <= SECOND;
        if has_room {
            *paid_until = next;
        }
        has_room
    }
}

#[cfg(test)]
mod tests {
    use std::time::{Duration, Instant};

    use super::Rates;

    #[test]
    fn a_second_allows_its_uses_and_then_an_even_pace() {
        let (rates, start) = (Rates::default(), Instant::now());
        let uses = |now| {
            let tries = 0..20;
            let taken = tries.filter(|_| rates.take("k19", "k19.x", 4, now));
            taken.count()
        };
        assert_eq!(uses(start), 4);
        assert_eq!(uses(start + Duration::from_millis(249)), 0);
        assert_eq!(uses(start + Duration::from_millis(500)), 2);
        assert_eq!(uses(start + Duration::from_secs(60)), 4);
    }

    #[test]
    fn components_and_purposes_do_not_share_a_rate() {
        let (rates, now) = (Rates::default(), Instant::now());
        assert!(rates.take("k02", "k02.data", 1, now));
        assert!(!rates.take("k02", "k02.data", 1, now));
        assert!(rates.take("k02", "k02.order", 1, now));
        assert!(rates.take("k02-admin", "k02.data", 1, now));
    }
}
