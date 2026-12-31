# 1. Repository structure

## 1.1 Top level

```
AGENTS.md            instructions for coding agents (CLAUDE.md only imports it)
README.md            what Mycelvion is, where to start
contracts/           language-neutral contracts (I-21), see the interface catalogue
docs/                project brief, HLD, interface catalogue, components, decisions, guidelines, operations
services/            one directory per deployable unit
libs/                shared libraries used by at least two services
deploy/              Helm charts, k3s and installation package (K18)
tools/               repository scripts, e.g. tools/check-file-size.sh
.github/             CI workflows, pull request template
```

A new top-level directory **MUST** be decided in an ADR. Code **MUST NOT** live in `docs/` or `contracts/`, and documents other than READMEs and changelogs **MUST NOT** live in `services/`.

## 1.2 Services

- One directory per deployable unit: `services/<kNN>-<unit>/`, e.g. `services/k18-keys/`, `services/k13-checkpoint/`. The prefix is the component number from the HLD, in lower case with two digits. The unit name is the one used in the component's LLD.
- A component may have several units; a unit belongs to exactly one component.
- A service talks to other services only through their contracts. It **MUST NOT** import another service's code. Shared code goes into `libs/`.

Every service has the same skeleton, adapted only to the idioms of its language (chapter 5):

```
services/k18-keys/
  README.md          fixed headings, see chapter 4
  CHANGELOG.md       Keep a Changelog format
  unit.json          what the unit provides and needs (contract k18.unit.v1, ADR-0043)
  unit.<part>.json   the same for every further unit of the same program
  <manifest>         Cargo.toml, pyproject.toml, package.json or go.mod, with a lock file
  src/
    api/             adapters for the contracts this service provides (HTTP, gRPC, events)
    domain/          the rules of the component; no I/O, no framework types
    adapters/        clients for stores, other services and external systems
    config/          loading and validating configuration
    main.<ext>       wiring only: read config, build objects, start
  tests/
    contract/        does the code fulfil the declared contract version?
    integration/     with real stores in containers
    configuration.json  what the test installation gives a unit that has a configuration
```

A service has no `Dockerfile` of its own. All services of one language are built with the shared one in `tools/containers/`, so that they have the same base image, the same user and nothing inside but the program; `tools/containers/build.sh` builds the images and `check.sh` checks them. A service that needs more than the shared file gives **MAY** have its own `Dockerfile` and states the reason in its README.

One program **MAY** run as several units if they need different rights or different ways to them, such as that of K02: the first unit is described in `unit.json`, every further one in `unit.<part>.json`. They share the image, the database and the configuration; what they do not share is a reason for a service of its own. A program that people start themselves, outside of an installation, such as the verifier of K13, says `"standalone": true` in its `unit.json`. A set of files that another unit gives out, such as the web application of K01, says `"served_by": "<unit>"`: it is built into the image of that unit and has none of its own.

A program that is not ours, such as a search engine, has a directory in `services/` as well, with only `unit.json`, which says how it runs, a README with its purpose, its licence and what to check before a new version, and, if the program needs any, its configuration in `files/`. `k18-companion` gives it its place in the installation ([K18 LLD](../components/K18-keys-package-operations/lld-operations.md) 5.1).

Unit tests sit where the language expects them (Rust: in the module; Python, TypeScript, Go: next to the file or in `tests/unit/`), but the choice is the same for all services of one language.

## 1.3 Inside `src/`

- **By feature first, then by layer.** Inside `domain/`, group by subject (`domain/keys/`, `domain/rotation/`), not by kind (`models/`, `services/`, `managers/`).
- **Dependencies point inwards:** `api` and `adapters` depend on `domain`, never the reverse. `domain` defines the interfaces (ports) that adapters implement.
- **No dumping grounds:** directories or files named `utils`, `helpers`, `misc`, `common` or `shared` **MUST NOT** be created. Name the thing by what it does (`retry`, `hash_chain`, `jwk`).
- A directory **SHOULD** hold at most about 15 files. When it grows beyond, split it by subject.

## 1.4 Shared libraries

A library in `libs/<name>/` is created only when at least two services need the same code and it has a clear owner. It has the same skeleton and the same rules as a service, a README naming its consumers, and its own version. Cryptographic helpers live only in libraries approved under chapter 7.

## 1.5 Generated code

Generated code (for example from OpenAPI or Protobuf) **MUST** be produced by a script in the service, **MUST** carry a header comment containing `@generated` and the source contract, and **MUST NOT** be edited by hand. It lives in `src/api/generated/` or the language's usual place and is exempt from the size limits in chapter 2.
