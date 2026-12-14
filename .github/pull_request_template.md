## What and why

<!-- One concern. Link the task, ADR, LLD section, invariants (I-xx) and contracts involved. -->

## Sensitive areas

<!-- Does this touch authentication, authorisation, cryptography, tokens, the evidence chain or the action path? If yes, say which; a second reviewer is required (guideline chapter 6.6). -->

## Checks

- [ ] Follows the [coding guideline](../docs/guidelines/README.md); size limits respected (`tools/check-file-size.sh`)
- [ ] Contract, LLD, README, changelog and doc comments updated where behaviour changed
- [ ] Tests added or updated; all checks pass
- [ ] No secrets, no personal data, no TODO without an issue
- [ ] Cryptography only via K18 or approved libraries, post-quantum rules of chapter 7 met

## Not done or not checked

<!-- Be explicit. -->
