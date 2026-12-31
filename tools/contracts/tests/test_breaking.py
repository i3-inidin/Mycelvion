"""Tests what breaks in every kind of contract."""

from installation import BUF, DIALECT, PROTO, TEXT, Installation, calls, events, shared

ENTRY = {"type": "object", "required": ["id"], "properties": {"id": shared("Id"), "state": {"enum": ["open"]}}}
MORE = {**ENTRY, "properties": {**ENTRY["properties"], "note": TEXT}}
STRICTER = {**MORE, "required": ["id", "note"]}
MORE_STATES = {**ENTRY, "properties": {**ENTRY["properties"], "state": {"enum": ["open", "closed"]}}}
SCHEMA = {"$schema": DIALECT, "description": "Version 0.1.0.", "x-mycelvion-contract": "k18.unit.v1"}


class Calls(Installation):
    """OpenAPI and Protobuf, compared by oasdiff and buf."""

    file = "k13-evidence.openapi.yaml"

    def test_new_optional_fields_are_compatible(self) -> None:
        self.assertEqual(self.breaks(self.file, calls(ENTRY, ENTRY), calls(MORE, MORE)), [])

    def test_a_request_may_not_ask_for_more(self) -> None:
        found = self.breaks(self.file, calls(ENTRY, ENTRY), calls(STRICTER, ENTRY))
        self.assertEqual(len(found), 1, found)
        self.assertIn("POST /v1/entries", found[0])
        self.assertIn("note", found[0])

    def test_an_answer_may_not_have_values_the_caller_does_not_know(self) -> None:
        self.assertEqual(self.breaks(self.file, calls(ENTRY, ENTRY), calls(MORE_STATES, ENTRY)), [])
        found = self.breaks(self.file, calls(ENTRY, ENTRY), calls(ENTRY, MORE_STATES))
        self.assertTrue(any("closed" in line and "200" in line for line in found), found)
        self.assertIn('createEntry: event state.state: value "closed" is new', found)

    def test_an_operation_that_is_gone(self) -> None:
        found = self.breaks(self.file, calls(ENTRY, ENTRY), {**calls(ENTRY, ENTRY), "paths": {}})
        self.assertEqual(len(found), 1, found)
        self.assertIn("/v1/entries", found[0])

    def test_types_in_a_second_file_belong_to_the_contract(self) -> None:
        reference = {"$ref": "k13-evidence.schemas.yaml#/$defs/Entry"}
        contract = {self.file: calls(reference, ENTRY)}
        second = [{"k13-evidence.schemas.yaml": {"$defs": {"Entry": entry}}} for entry in (ENTRY, STRICTER)]
        results = self.compare({**contract, **second[0]}, {**contract, **second[1]})
        self.assertEqual(list(results), ["k13.evidence.v1"])
        self.assertIn("note", results["k13.evidence.v1"].breaking[0])

    def test_callers_that_are_refused(self) -> None:
        either = [{"mtls": []}, {"mtls": [], "accessToken": []}]
        old = calls(ENTRY, ENTRY, security=either)
        self.assertEqual(self.breaks(self.file, calls(ENTRY, ENTRY), old), [])
        found = self.breaks(self.file, old, calls(ENTRY, ENTRY, security=either[1:]))
        self.assertIn("createEntry: callers with mtls are refused", found)
        fewer = calls(ENTRY, ENTRY, security=either, **{"x-mycelvion-consumers": ["k02"]})
        found = self.breaks(self.file, old, fewer)
        self.assertEqual(found, ["k03 may no longer call createEntry"])

    def test_calls_over_grpc_belong_to_the_contract_of_their_name(self) -> None:
        path = "proto/mycelvion/k13/v1/evidence.proto"
        old = {self.file: calls(ENTRY, ENTRY), "proto/buf.yaml": BUF, path: PROTO}
        self.assertEqual(self.compare(old, {**old, path: PROTO.replace("}", "  string note = 3;\n}")}), {})
        result = self.compare(old, {**old, path: PROTO.replace("  string type = 2;\n", "")})["k13.evidence.v1"]
        self.assertEqual(len(result.breaking), 1, result.breaking)
        self.assertIn("gRPC: ", result.breaking[0])
        self.assertIn("needs version 0.2.0", result.problem)


class Messages(Installation):
    """Events, documents, evidence types and catalogues."""

    def test_events_are_read_by_old_and_new_versions(self) -> None:
        file, place = "k18-events.asyncapi.yaml", "k18.key.rotated on mycelvion.k18.keys"
        self.assertEqual(self.breaks(file, events(ENTRY), events(MORE)), [])
        self.assertEqual(self.breaks(file, events(ENTRY), events(STRICTER)), [f"{place}.data.note: is required now"])
        found = self.breaks(file, events(ENTRY), events(MORE_STATES))
        self.assertEqual(found, [f'{place}.data.state: value "closed" is new'])
        moved = events(ENTRY)
        moved["channels"]["keys"]["address"] = "mycelvion.k18.other"
        self.assertEqual(self.breaks(file, events(ENTRY), moved), [f"{place} is gone"])

    def test_documents_stay_valid(self) -> None:
        old = {**SCHEMA, **ENTRY, "additionalProperties": False}
        found = self.breaks("k18-unit.schema.yaml", old, {**old, **STRICTER})
        self.assertEqual(found, ["document.note: is required now", "document.note: is accepted now"])

    def test_writers_of_evidence_keep_their_types_and_fields(self) -> None:
        def types(fields: dict, writers: list[str], **more: bool) -> dict:
            head = {"contract": "k13.event-types.v1", "version": "0.1.0", "retention_classes": {}}
            return {**head, "types": {"f.access": {"version": 1, "writers": writers, "fields": fields, **more}}}

        def compare(fields: dict, writers: list[str], **more: bool) -> list[str]:
            second = {"version": "0.1.0", "types": {}}
            old = {"k13-event-types.yaml": types(known, ["k03", "k09"]), "k13-event-types.operations.yaml": second}
            new = {**old, "k13-event-types.yaml": types(fields, writers, **more)}
            return self.compare(old, new)["k13.event-types.v1"].breaking

        known = {"decision": {"type": "code", "values": ["allowed", "denied"]}, "step": {"type": "number"}}
        self.assertEqual(compare({**known, "rule": {"type": "ref"}}, ["k03", "k09", "k10"]), [])
        found = compare({"decision": known["decision"]}, ["k03", "k09"])
        self.assertEqual(found, ["f.access fields.step: is no longer accepted"])
        fewer = {**known, "decision": {"type": "code", "values": ["allowed"]}}
        self.assertEqual(compare(fewer, ["k03", "k09"]), ['f.access fields.decision: value "denied" is gone'])
        self.assertEqual(compare(known, ["k09"]), ["k03 may no longer write f.access"])
        # The units of a component lose what its name allowed them.
        found = compare(known, ["k03", "k09"], exact=True)
        self.assertEqual(found, ["f.access: only k03, k09 may write it, and no other unit"])

    def test_a_version_of_a_type_stays_known(self) -> None:
        def types(node: dict, versions: list[dict]) -> dict[str, dict]:
            head = {"contract": "k13.event-types.v1", "version": "0.1.0", "retention_classes": {}}
            return {
                "k13-event-types.yaml": {**head, "types": {"f.access": node}},
                "k13-event-types.operations.yaml": {"version": "0.1.0", "types": {}},
                "k13-event-types.released.yaml": {"released": {"f.access": versions}},
            }

        first = {"version": 1, "writers": ["k03"], "fields": {"step": {"type": "number"}}}
        second = {**first, "version": 2, "fields": {}}
        old = types({**first, "next": second}, [])
        for versions, breaks in (([], ["f.access version 1 is gone"]), ([{**first, "until": "1.0.0"}], [])):
            result = self.compare(old, types(second, versions))["k13.event-types.v1"]
            self.assertEqual(result.breaking, breaks)

    def test_error_codes_keep_what_they_ask_the_caller_to_do(self) -> None:
        entry = {"code": "invalid.name", "status": 400, "reaction": "abort", "title": "A", "admin_message": "B"}
        old = {"x-mycelvion-contract": "k03.errors.v1", "version": "0.1.0", "errors": [entry]}
        same = [{**entry, "title": "Other words"}, {**entry, "code": "invalid.size"}]
        self.assertEqual(self.breaks("k03-errors.yaml", old, {**old, "errors": same}), [])
        found = self.breaks("k03-errors.yaml", old, {**old, "errors": [{**entry, "status": 422}]})
        self.assertEqual(found, ["invalid.name: status 400 -> 422"])
        self.assertEqual(self.breaks("k03-errors.yaml", old, {**old, "errors": []}), ["invalid.name is gone"])

    def test_entries_of_a_plain_catalogue(self) -> None:
        entry = {"id": "audit", "description": "Words for people", "paths": ["f", "w"], "agents_allowed": False}
        old = {"contract": "k03.catalogues.v1", "version": "0.1.0", "purposes": [entry], "parameters": ENTRY}
        more = [{**entry, "description": "Other words here", "paths": ["f", "w", "h"]}, {**entry, "id": "learn"}]
        self.assertEqual(self.breaks("k03-catalogues.yaml", old, {**old, "purposes": more}), [])
        fewer = {**old, "purposes": [{**entry, "paths": ["f"], "agents_allowed": True}], "parameters": STRICTER}
        found = ['purposes.audit.paths."w" is gone', "purposes.audit.agents_allowed: False -> True"]
        found.append("parameters.note: is required now")
        self.assertEqual(self.breaks("k03-catalogues.yaml", old, fewer), found)

    def test_lines_of_a_cedar_schema(self) -> None:
        old = "// Schema (contract k03.policy-schema.v1). Version 0.1.0.\nentity Area;\nentity Group; // words\n"
        self.assertEqual(self.breaks("k03-policy.cedarschema", old, old.replace("words", "other words")), [])
        found = self.breaks("k03-policy.cedarschema", old, old.replace("entity Group;", "entity Team;"))
        self.assertEqual(found, ["entity Group; is gone"])
