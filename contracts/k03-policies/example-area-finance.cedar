// Example area policy set "finance" (tier "area"). Shows how the authorisation-like
// parts of the Actarius rulebook move to K03 (O-02, ADR-0017): the role
// payment.approve. Amount limits belong to K16, content rules to the K11 rulebook.
// Licence: AGPL-3.0-only

@id("finance.payment.create")
@reason("role accounts-payable")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"payment.create", resource is Mycelvion::Target)
when { principal in Mycelvion::Group::"accounts-payable" && resource.kind == "erp-payment" };

@id("finance.payment.approve")
@reason("role payment-approver")
permit (principal is Mycelvion::Person, action == Mycelvion::Action::"payment.approve", resource is Mycelvion::Target)
when { principal in Mycelvion::Group::"payment-approvers" && resource.kind == "erp-payment" };

@id("finance.payment.agents-supervised")
@reason("autonomy")
forbid (principal, action == Mycelvion::Action::"payment.create", resource)
when { context has agent && context.autonomy == "unattended" };
