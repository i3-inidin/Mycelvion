// Example area rules for the "public front" area (tier "area", ADR-0027): the front agent's
// service account answers about orders and public information and books consultations.
// The baseline limits what each identity level may see. Licence: AGPL-3.0-only

@id("front.sa.read")
@reason("function right of the front service account")
permit (principal == Mycelvion::ServiceAccount::"sa-front", action in [Mycelvion::Action::"read", Mycelvion::Action::"disclose"], resource is Mycelvion::Target)
when { ["order", "public-info"].contains(resource.kind) };

@id("front.sa.booking")
@reason("S3: book a consultation, final after double opt-in")
permit (principal == Mycelvion::ServiceAccount::"sa-front", action == Mycelvion::Action::"calendar.write", resource is Mycelvion::Target)
when { resource.kind == "booking" };
