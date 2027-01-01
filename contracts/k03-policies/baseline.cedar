// K03 baseline policy set (tier "baseline"), shipped and signed with the product release.
// Only forbid rules. Customer policy sets cannot weaken them (Cedar: forbid wins).
// K03 LLD, section 5.1. Version: 12. Licence: AGPL-3.0-only

@id("baseline.area.principal")
@reason("I-15")
forbid (principal, action, resource)
when { principal has areas && !principal.areas.contains(context.area) };

@id("baseline.area.resource")
@reason("I-15; organisation-wide exception of ADR-0024")
forbid (principal, action, resource)
when { resource has area && resource.area != context.area }
// ADR-0024 (D1 = A): within one installation, the address book, free/busy times and inbound
// agent requests may cross areas. Content (calendar entries, documents, mail) never does.
unless {
  (action == Mycelvion::Action::"read" && resource is Mycelvion::Target &&
   ["directory", "calendar.free-busy"].contains(resource.kind)) ||
  (action == Mycelvion::Action::"agent.request" && resource is Mycelvion::Agent)
};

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

// A model has no data class of its own, so the class of what it gets counts here.
@id("baseline.purpose.input-data-class")
@reason("I-04, I-19")
forbid (principal, action == Mycelvion::Action::"model.use", resource)
when { context has data_class && !context.purpose.data_classes.contains(context.data_class) };

// A component asks models in the tests of agents, and nothing else.
@id("baseline.purpose.agent-test")
@reason("K08 LLD 4.3: test data only")
forbid (principal, action, resource)
when { context.purpose == Mycelvion::Purpose::"agent-test" }
unless {
  principal is Mycelvion::Service && action == Mycelvion::Action::"model.use"
};

@id("baseline.personal-store.owner")
@reason("I-13")
forbid (principal, action in [Mycelvion::Action::"personal.read", Mycelvion::Action::"personal.write"], resource)
unless { resource is Mycelvion::PersonalStore && resource.owner == principal };

// Without the data class of the input nobody knows whether the model may receive it.
@id("baseline.model.data-class")
@reason("I-19")
forbid (principal, action == Mycelvion::Action::"model.use", resource)
unless { context has data_class && resource has data_classes && resource.data_classes.contains(context.data_class) };

// Special categories of personal data never leave the installation. This relies on K10: it calls a local model
// only behind a program of the installation, and the location of a provider cannot change (K10 LLD 1.1, 3.1, 5.1).
@id("baseline.model.special-data-local")
@reason("GDPR Art. 9 and 10")
forbid (principal, action == Mycelvion::Action::"model.use", resource)
when { context has data_class && context.data_class == "personal-special" }
unless { resource has location && resource.location == "local" };

@id("baseline.approve.person-only")
@reason("I-06")
forbid (principal, action in [Mycelvion::Action::"approve", Mycelvion::Action::"task.complete"], resource)
when { context has agent || context has intermediary };

@id("baseline.execute.assist")
@reason("autonomy")
forbid (principal, action in Mycelvion::Action::"execute", resource)
when { context.autonomy == "assist" };

// K02, K03 and K11 say whether the caller is somebody else than whoever asked, proposed or declared.
@id("baseline.policy.second-person")
@reason("four-eyes")
forbid (principal, action in [
  Mycelvion::Action::"policy.approve", Mycelvion::Action::"rule.approve", Mycelvion::Action::"action.approve",
  Mycelvion::Action::"identity.approve"
], resource)
unless { !(context has agent) && context has second_person && context.second_person };

@id("baseline.admin.no-agent")
@reason("I-06")
forbid (principal, action in [
  Mycelvion::Action::"policy.read", Mycelvion::Action::"policy.manage", Mycelvion::Action::"audit.read",
  Mycelvion::Action::"rule.read", Mycelvion::Action::"rule.manage",
  Mycelvion::Action::"model.manage", Mycelvion::Action::"knowledge.manage",
  Mycelvion::Action::"feature.manage", Mycelvion::Action::"secret.manage",
  Mycelvion::Action::"cost.read", Mycelvion::Action::"cost.manage",
  Mycelvion::Action::"identity.read", Mycelvion::Action::"identity.manage", Mycelvion::Action::"identity.approve",
  Mycelvion::Action::"quality.read", Mycelvion::Action::"quality.manage",
  Mycelvion::Action::"privacy.read", Mycelvion::Action::"privacy.manage", Mycelvion::Action::"pilot.manage",
  Mycelvion::Action::"legal-hold.read", Mycelvion::Action::"legal-hold.manage",
  Mycelvion::Action::"incident.read", Mycelvion::Action::"incident.manage",
  Mycelvion::Action::"halt.order", Mycelvion::Action::"halt.release"
], resource)
when { context has agent };

@id("baseline.registry.no-agent")
@reason("I-16: agents never read, manage or admit registry entries")
forbid (principal, action in [Mycelvion::Action::"registry.read", Mycelvion::Action::"registry.manage", Mycelvion::Action::"registry.admit"], resource)
when { context has agent };

@id("baseline.registry.no-self-admission")
@reason("K04 four-eyes: the owner never admits their own entry")
forbid (principal, action == Mycelvion::Action::"registry.admit", resource is Mycelvion::RegistryEntry)
when { resource.owner == principal };

@id("baseline.rule-of-two.effect")
@reason("I-07: untrusted input and sensitive data already in the session")
forbid (principal, action in Mycelvion::Action::"execute", resource)
when { context has session && context.session.untrusted_input && context.session.sensitive_data };

@id("baseline.rule-of-two.sensitive")
@reason("I-07: untrusted input and external effect already in the session")
forbid (principal, action == Mycelvion::Action::"read", resource)
when {
  context has session && context.session.untrusted_input && context.session.external_effect &&
  resource has data_class && ["confidential", "restricted", "personal-special"].contains(resource.data_class)
};

// Service accounts of organisational agents (ADR-0025): they act only through their agent,
// only when a person on the account's user list instructed it, and never approve.
@id("baseline.service-account.agent-only")
@reason("ADR-0025, I-22")
forbid (principal is Mycelvion::ServiceAccount, action, resource)
unless { context has agent && context has delegation };

@id("baseline.service-account.instructor")
@reason("ADR-0025: user list")
forbid (principal is Mycelvion::ServiceAccount, action, resource)
unless { (context has instructed_by && context.instructed_by in principal.users &&
          context.instructed_by.state == "active") ||
         (context has requester && principal has external && principal.external) };

// External requesters of front agents (ADR-0027). Unknown requesters (E0) get public data
// only; verified requesters (E1, E2) only records of their bound customer reference; nobody
// from outside changes, deletes or pays.
@id("baseline.external.e0-public-only")
@reason("ADR-0027: level E0")
forbid (principal, action in [Mycelvion::Action::"read", Mycelvion::Action::"disclose"], resource)
when { context has requester && context.requester.level == "E0" &&
       resource has data_class && resource.data_class != "public" &&
       !(resource is Mycelvion::Target && ["calendar.free-busy", "places"].contains(resource.kind)) };

@id("baseline.external.own-reference")
@reason("ADR-0027: requester-self")
forbid (principal, action in [Mycelvion::Action::"read", Mycelvion::Action::"disclose"], resource)
when { context has requester && resource is Mycelvion::Target && resource has reference &&
       !(context.requester has reference && context.requester.reference == resource.reference) };

@id("baseline.external.no-change")
@reason("ADR-0027: contract changes, cancellations and payments go to a person")
forbid (principal, action in [Mycelvion::Action::"change", Mycelvion::Action::"delete", Mycelvion::Action::"payment.create", Mycelvion::Action::"approve"], resource)
when { context has requester && context.requester.level != "E2" };

@id("baseline.external.front-only")
@reason("ADR-0027: an external requester appears only in sessions of a front service account")
forbid (principal, action, resource)
when { context has requester &&
       !(principal is Mycelvion::ServiceAccount && principal has external && principal.external) };
