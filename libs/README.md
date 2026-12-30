# Libraries

Code that at least two services need, one directory per library ([guideline 1.4](../docs/guidelines/01-repository-structure.md)). Each library has its own manifest and version, and its README names its consumers.

- The prefix names the language: `go-…`, `rust-…` or `ts-…`.
- Libraries do not decide anything that belongs to a component; they carry what every component must do the same way: identity, errors, evidence, halt, events, contracts.
- Cryptography lives only in the libraries approved in [guideline 7.6](../docs/guidelines/07-post-quantum-cryptography.md) and ADR-0041.
