// K03 default policy set (tier "default"), shipped with the product; a customer may
// disable single rules per area, but not change the baseline. Only the shipped rules decide
// about policy sets and halts, so a rule that names one of these actions cannot be disabled.
// K03 LLD, section 5.1.
// Version: 12. Licence: AGPL-3.0-only

@id("default.read.source-rights-groups")
@reason("source rights")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"read", resource is Mycelvion::Document)
when { principal in resource.readers };

@id("default.read.source-rights-persons")
@reason("source rights")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"read", resource is Mycelvion::Document)
when { resource.reader_persons.contains(principal) };

@id("default.personal-store.owner")
@reason("I-13")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"personal.read", Mycelvion::Action::"personal.write"], resource is Mycelvion::PersonalStore)
when { resource.owner == principal };

@id("default.model.use")
@reason("model access")
permit (principal, action == Mycelvion::Action::"model.use", resource is Mycelvion::Model);

@id("default.model.admins-manage")
@reason("K10 LLD 5.1: model administrators keep providers and models, and the routing rules of their area")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"model.manage", resource is Mycelvion::ModelCatalogue)
when { principal in Mycelvion::Group::"model-admins" };

@id("default.write.space-writers")
@reason("space rights")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"write", resource is Mycelvion::KnowledgeSpace)
when { principal in resource.writers };

// Without this rule nobody could connect the first source. The mapping of a source decides who reads
// its content, so the group starts empty and the operator names its members in its IDM.
@id("default.knowledge.admins-manage")
@reason("K09 LLD 2: administrators of the knowledge of the area")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"knowledge.manage", resource is Mycelvion::KnowledgeScope)
when { principal in Mycelvion::Group::"knowledge-admins" };

@id("default.feature.admins-manage")
@reason("ADR-0028: operator feature administrators of the area")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"feature.manage", resource is Mycelvion::Feature)
when { principal in Mycelvion::Group::"feature-admins" };

@id("default.secret.admins-manage")
@reason("ADR-0038: operator secret administrators; values stay write-only")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"secret.manage", resource is Mycelvion::Secret)
when { principal in Mycelvion::Group::"secret-admins" };

// Without these two rules nobody in a new installation could propose the first area policy or read
// the evidence chain. The operator names the members in its IDM; both groups start empty.
@id("default.policy.admins-manage")
@reason("policy administrators of the area; a second one approves (baseline.policy.second-person)")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"policy.read", Mycelvion::Action::"policy.manage", Mycelvion::Action::"policy.approve"], resource is Mycelvion::PolicySet)
when { principal in Mycelvion::Group::"policy-admins" };

@id("default.rule.admins-manage")
@reason("K11 LLD 3.2: rule administrators of the area; a second one approves (baseline.policy.second-person)")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"rule.read", Mycelvion::Action::"rule.manage", Mycelvion::Action::"rule.approve"], resource is Mycelvion::RuleSet)
when { principal in Mycelvion::Group::"rule-admins" };

// An area that wants other people for payments than for mails disables this rule and grants
// action.approve to its own groups, by context.action_type or context.amount_cents.
@id("default.action.approvers")
@reason("K11 LLD 3.4: people who decide actions that a rule refers to a person")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"action.approve", resource is Mycelvion::Target)
when { principal in Mycelvion::Group::"action-approvers" };

// Whom a workflow asks is in its definition, which somebody else has admitted (K04).
@id("default.task.members-complete")
@reason("K07 LLD 3: the members of a group complete the tasks that a workflow has for it")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"task.complete", resource is Mycelvion::Group)
when { principal in resource };

@id("default.audit.auditors-read")
@reason("K13 LLD 5.1: internal audit and security read the entries of their area")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"audit.read", resource is Mycelvion::AuditScope)
when { principal in Mycelvion::Group::"auditors" };

@id("default.cost.admins-manage")
@reason("K16 LLD 4: cost administrators see the costs of their area and set its budgets and limits")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"cost.read", Mycelvion::Action::"cost.manage"], resource is Mycelvion::CostScope)
when { principal in Mycelvion::Group::"cost-admins" };

// Whoever owns an agent or answers for it needs no rule: K02 knows them. These people act when others
// have left, and approve what one person must not decide alone (I-06). K02 asks for the second person.
@id("default.identity.admins-manage")
@reason("K02 LLD part 5, 4: area administrators look after the agents and service accounts of their area")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"identity.read", Mycelvion::Action::"identity.manage", Mycelvion::Action::"identity.approve"], resource is Mycelvion::IdentityScope)
when { principal in Mycelvion::Group::"area-admins" };

@id("default.identity.auditors-read")
@reason("K02 LLD part 5, 4: auditors see who lets which agent do what")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"identity.read", resource is Mycelvion::IdentityScope)
when { principal in Mycelvion::Group::"auditors" };

// Quality runs are about the assistant, never about people. They cost what their questions cost.
@id("default.quality.admins-manage")
@reason("K15 LLD 4: quality administrators see the quality runs of their area and start one")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"quality.read", Mycelvion::Action::"quality.manage"], resource is Mycelvion::QualityScope)
when { principal in Mycelvion::Group::"quality-admins" };

@id("default.quality.auditors-read")
@reason("internal audit and security see whether the pilot targets are met")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"quality.read", resource is Mycelvion::QualityScope)
when { principal in Mycelvion::Group::"auditors" };

// Without these rules nobody could answer for a person who cannot sign in any more, or keep data that a
// legal claim needs. The operator names the members in its IDM; both groups start empty. K17 asks for
// the second person of a legal hold.
@id("default.privacy.officers-manage")
@reason("K17 LLD 3.3: data protection officers open, see and decide the data requests of their area")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"privacy.read", Mycelvion::Action::"privacy.manage"], resource is Mycelvion::PrivacyScope)
when { principal in Mycelvion::Group::"privacy-officers" };

// A works council or another body that represents employees sees how the area is set up, and never what
// somebody does with it: entries of the evidence chain, costs and requests of people need other rights.
// The operator names the members in its IDM; the group starts empty.
@id("default.review.reviewers-read")
@reason("K17 LLD 4: the review role sees the configuration of its area")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"privacy.read", Mycelvion::Action::"policy.read", Mycelvion::Action::"rule.read", Mycelvion::Action::"registry.read"], resource)
when { principal in Mycelvion::Group::"reviewers" };

@id("default.pilot.admins-manage")
@reason("K17 LLD 5: operator feature administrators switch the pilot mode")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"pilot.manage", resource is Mycelvion::PrivacyScope)
when { principal in Mycelvion::Group::"feature-admins" };

@id("default.legal-hold.officers-manage")
@reason("K17 LLD 3.1: legal hold officers propose, confirm and release the holds of their area")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"legal-hold.read", Mycelvion::Action::"legal-hold.manage"], resource is Mycelvion::PrivacyScope)
when { principal in Mycelvion::Group::"legal-hold-officers" };

@id("default.legal-hold.privacy-officers-read")
@reason("K17 LLD 3.1: data protection officers see why data of a person is kept")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"legal-hold.read", resource is Mycelvion::PrivacyScope)
when { principal in Mycelvion::Group::"privacy-officers" };

// Incidents are about agents, tools and the platform, never about people (I-12, K21 LLD 2).
@id("default.incident.owners-handle")
@reason("who answers for an agent or a tool handles its incidents")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"incident.read", Mycelvion::Action::"incident.manage"], resource is Mycelvion::Incident)
when { resource.owners.contains(principal) };

@id("default.incident.admins-handle")
@reason("operations handles every incident of its area and sets the rules")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"incident.read", Mycelvion::Action::"incident.manage"], resource)
when { principal in Mycelvion::Group::"incident-admins" };

@id("default.incident.auditors-read")
@reason("internal audit and security see the incidents of their area and the rules")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"incident.read", resource)
when { principal in Mycelvion::Group::"auditors" };

// Halts and releases (K14 LLD 3.2 to 3.4). K14 asks for the second person of an installation halt.
@id("default.halt.operators")
@reason("halt operators stop and release everything below the installation")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"halt.order", Mycelvion::Action::"halt.release"], resource is Mycelvion::HaltScope)
when { principal in Mycelvion::Group::"halt-operators" && resource.scope != "installation" };

@id("default.halt.installation")
@reason("the role halt.installation stops and releases the whole installation")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"halt.order", Mycelvion::Action::"halt.release"], resource is Mycelvion::HaltScope)
when { principal in Mycelvion::Group::"halt-installation" && resource.scope == "installation" };

@id("default.registry.owner-manages")
@reason("K04 owner and responsible person")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"registry.read", Mycelvion::Action::"registry.manage"], resource is Mycelvion::RegistryEntry)
when { resource.owner == principal || (resource has responsible && resource.responsible == principal) };

// Without this rule nobody could stop or hand over an entry whose owner has left. Four eyes remain:
// K04 lets nobody decide about an admission they asked for or a version they registered.
@id("default.registry.admins-manage")
@reason("K04 registry admins of the area")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"registry.read", Mycelvion::Action::"registry.manage"], resource is Mycelvion::RegistryEntry)
when { principal in Mycelvion::Group::"registry-admins" };

@id("default.registry.auditors-read")
@reason("internal audit and security see what is admitted in their area")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"registry.read", resource is Mycelvion::RegistryEntry)
when { principal in Mycelvion::Group::"auditors" };

@id("default.registry.admins-admit")
@reason("K04 registry admins of the area")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"registry.admit", resource is Mycelvion::RegistryEntry)
when { principal in Mycelvion::Group::"registry-admins" && resource.risk_class != "high" };

// Organisation-wide rights (ADR-0022). They are rights of people, mirrored from what the
// customer's IDM and target systems allow everyone; an agent uses them only when the
// person's delegation names the scope. A customer disables them per area if not wanted.

@id("default.org.directory-read")
@reason("organisation-wide: everyone may read the address book")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"read", resource is Mycelvion::Target)
when { resource.kind == "directory" && principal.state == "active" };

@id("default.org.free-busy-read")
@reason("organisation-wide: everyone may see other people's free/busy times")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"read", resource is Mycelvion::Target)
when { resource.kind == "calendar.free-busy" && principal.state == "active" };

@id("default.own.calendar-mailbox")
@reason("own resources")
permit (principal is Mycelvion::Person, action in [Mycelvion::Action::"read", Mycelvion::Action::"disclose"], resource is Mycelvion::Target)
when { resource has owner && resource.owner == principal };

@id("default.agent.request-listed")
@reason("agent directory: listed agents may be asked by active people of the installation")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"agent.request", resource is Mycelvion::Agent)
when { resource has listed && resource.listed && resource.state == "active" && principal.state == "active" };

@id("default.agent.request-external")
@reason("ADR-0027: agents on the area's external allow-list may be asked by active people of that area")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"agent.request", resource is Mycelvion::ExternalAgent)
when { resource.state == "active" && principal.state == "active" && context.area == resource.area };

// Own resources (G-01 of the use-case simulation, run 01): a person may create, change and
// delete in their own mailbox, calendar and files. An agent uses this only when the person's
// delegation names the scope (e.g. write:calendar/self) and the step is in a signed plan; the
// baseline still applies (areas, autonomy, rule of two).

@id("default.own.write")
@reason("own resources")
permit (principal is Mycelvion::Person, action in Mycelvion::Action::"write", resource is Mycelvion::Target)
when { resource has owner && resource.owner == principal };

@id("default.own.change")
@reason("own resources")
permit (principal is Mycelvion::Person, action in Mycelvion::Action::"change", resource is Mycelvion::Target)
when { resource has owner && resource.owner == principal };

@id("default.own.delete")
@reason("own resources")
permit (principal is Mycelvion::Person, action in Mycelvion::Action::"delete", resource is Mycelvion::Target)
when { resource has owner && resource.owner == principal };

@id("default.org.ticket-self")
@reason("organisation-wide: everyone may open a ticket in the area's ticket systems; the requester is the principal, and K11 opens none until it can say so there")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"ticket.create", resource is Mycelvion::Target)
when { resource.kind == "ticket" && principal.state == "active" };

@id("default.org.places-read")
@reason("organisation-wide: everyone may see rooms and their availability")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"read", resource is Mycelvion::Target)
when { resource.kind == "places" && principal.state == "active" };

// Reporting lines (ADR-0026): a manager sees whether a direct report is absent, never why.
// Target kind "absence" carries only date ranges and the state absent (K09 LLD 3.5).
// Switchable (ADR-0028): K03 drops this rule in areas where the feature is off.
@id("default.team.absence-read")
@reason("ADR-0026: availability only")
@feature("people.manager-absence-read")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"read", resource is Mycelvion::Target)
when { resource.kind == "absence" && resource has owner && resource.owner has manager &&
       resource.owner.manager == principal && principal.state == "active" };
