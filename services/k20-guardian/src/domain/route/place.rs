//! The parameter of a route that names a place at the tool, and so could name another one than the
//! target (K20 LLD 5.1).

use std::sync::Arc;

use unicode_normalization::is_nfc;

use super::{Description, Target};
use crate::domain::action_type::ActionType;

/// Returns the parameter that is compared with the target. A route for an action type with a place
/// has to say whether that is so, because forgetting it would look like a decision.
pub(super) fn compared<'a>(
    described: &'a Description,
    action: &ActionType,
) -> Result<Option<&'a str>, String> {
    match (&action.place, &described.place, &described.place_inside) {
        (_, Some(_), Some(_)) => Err("it has both place and place_inside".to_owned()),
        (Some(known), None, None) => Err(format!(
            "{known} names a place, so it needs place or place_inside"
        )),
        (Some(known), Some(said), None) | (Some(known), None, Some(said)) if said != known => {
            Err(format!("{known} names the place, and not {said}"))
        }
        (Some(known), None, Some(_)) if !action.place_can_be_inside => {
            Err(format!("{known} is always the target, not inside it"))
        }
        (None, None, Some(_)) => Err("nothing in its action type names a place".to_owned()),
        (_, same, _) => Ok(same.as_deref()),
    }
}

/// Checks that a parameter can say the same as the resources of these targets. Otherwise every
/// request for one of them would be blocked.
pub(super) fn can_be<'a>(
    name: &str,
    action: &ActionType,
    targets: impl Iterator<Item = &'a Arc<Target>>,
) -> Result<(), String> {
    if !action.always_has_text(name) {
        return Err(format!("its place {name} is no text that is always there"));
    }
    for target in targets {
        let (target, resource) = (&target.name, &target.resource);
        // K11 brings every parameter into this form.
        if !is_nfc(resource) {
            return Err(format!("the resource of {target} is not in Unicode NFC"));
        }
        let fits = action.admits(name, resource);
        fits.map_err(|reason| format!("{name} cannot be the resource of {target}: {reason}"))?;
    }
    Ok(())
}
