// K03 baseline policy set (tier "baseline"), shipped and signed with the product release.
// Only forbid rules. Customer policy sets cannot weaken them (Cedar: forbid wins).
// K03 LLD, section 5.2. Licence: AGPL-3.0-only

@id("baseline.area.principal")
@reason("I-15")
forbid (principal, action, resource)
when { principal has areas && !principal.areas.contains(context.area) };

@id("baseline.area.resource")
@reason("I-15")
forbid (principal, action, resource)
when { resource has area && resource.area != context.area };

@id("baseline.principal.inactive")
@reason("K02 state")
forbid (principal, action, resource)
when { principal has state && principal.state != "active" };

@id("baseline.agent.inactive")
@reason("K02 state")
forbid (principal, action, resource)
when { context has agent && context.agent.state != "active" };

@id("baseline.agent.area")
@reason("I-15")
forbid (principal, action, resource)
when { context has agent && context.agent.area != context.area };

@id("baseline.agent.delegation")
@reason("I-16")
forbid (principal, action, resource)
when { context has agent && !(context has delegation) };

@id("baseline.purpose.agents")
@reason("purpose catalogue")
forbid (principal, action, resource)
when { context has agent && !context.purpose.agents_allowed };

@id("baseline.purpose.path")
@reason("purpose catalogue")
forbid (principal, action, resource)
when { !context.purpose.paths.contains(context.path) };

@id("baseline.purpose.data-class")
@reason("I-04")
forbid (principal, action, resource)
when { resource has data_class && !context.purpose.data_classes.contains(resource.data_class) };

@id("baseline.personal-store.owner")
@reason("I-13")
forbid (principal, action in [Mycelvion::Action::"personal.read", Mycelvion::Action::"personal.write"], resource)
unless { resource is Mycelvion::PersonalStore && resource.owner == principal };

@id("baseline.model.data-class")
@reason("I-19")
forbid (principal, action == Mycelvion::Action::"model.use", resource)
when { resource has data_classes && !resource.data_classes.contains(context.data_class) };

@id("baseline.approve.person-only")
@reason("I-06")
forbid (principal, action in Mycelvion::Action::"approve", resource)
when { context has agent || context has intermediary };

@id("baseline.execute.assist")
@reason("autonomy")
forbid (principal, action in Mycelvion::Action::"execute", resource)
when { context.autonomy == "assist" };

@id("baseline.policy.second-person")
@reason("four-eyes")
forbid (principal, action == Mycelvion::Action::"policy.approve", resource)
unless { !(context has agent) && context has second_person && context.second_person };

@id("baseline.admin.no-agent")
@reason("I-06")
forbid (principal, action in [Mycelvion::Action::"policy.manage", Mycelvion::Action::"audit.read"], resource)
when { context has agent };
