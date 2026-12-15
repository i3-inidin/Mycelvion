// Example area rules for an HR service account (tier "area", ADR-0025). The account sa-hr may
// read leave records of the area for its organisational agent; it may disclose a record only
// to the person the record is about (requester-self, ADR-0023). Licence: AGPL-3.0-only

@id("hr.sa.leave-read")
@reason("function right of the HR service account")
permit (principal == Mycelvion::ServiceAccount::"sa-hr", action == Mycelvion::Action::"read", resource is Mycelvion::Target)
when { resource.kind == "hr.leave" };

@id("hr.sa.leave-disclose-self")
@reason("ADR-0023 requester-self")
permit (principal == Mycelvion::ServiceAccount::"sa-hr", action == Mycelvion::Action::"disclose", resource is Mycelvion::Target)
when { resource.kind == "hr.leave" && resource has owner && context has instructed_by &&
       resource.owner == context.instructed_by };
