// K03 default policy set (tier "default"), shipped with the product; a customer may
// disable single rules per area, but not change the baseline. K03 LLD, section 5.2.
// Licence: AGPL-3.0-only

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

@id("default.write.space-writers")
@reason("space rights")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"write", resource is Mycelvion::KnowledgeSpace)
when { principal in resource.writers };

@id("default.registry.owner-manages")
@reason("K04 owner")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"registry.manage", resource is Mycelvion::RegistryEntry)
when { resource.owner == principal };

@id("default.registry.admins-admit")
@reason("K04 registry admins of the area")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"registry.admit", resource is Mycelvion::RegistryEntry)
when { principal in Mycelvion::Group::"registry-admins" && resource.risk_class != "high" };
