# k01-web

## Purpose

The web application of K01: people work with the knowledge of their organisation in a browser. This unit is no program that runs in an installation, but a set of files; [`k01-access`](../k01-access/README.md) has them in its image and gives them out (`served_by` in `unit.json`). Design: [LLD](../../docs/components/K01-access/lld.md) 2.1, sign-in and session in its [part 4](../../docs/components/K01-access/lld-edge.md).

Built so far: the way to the sign-in and back, signing out, and what people read when something does not work. Whoever is signed in sees that the rest is not there yet.

| Directory | What is in it |
|---|---|
| `src/domain` | What the application knows and does, without the browser and without React |
| `src/adapters` | K01 (`k01`) and the browser (`browser`), as the domain wants to see them |
| `src/views` | What people see, in React. A view shows the state of the domain and hands on what somebody does |
| `src/languages` | All texts, one file for each language |
| `build` | Makes the files that K01 gives out |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k01.web.v1` | 0.3 | called: `getSession`, `signOut`; `signIn` is opened by the browser |
| `k01.errors.v1` | 0.3 | which text a person reads for which error |

## Run locally

`node build/build.ts <directory> <version>` writes the application into a directory. It works only together with K01, at the same address.

## Test

`tools/ci/check-typescript.sh services/k01-web` runs every check; `node --test` in this directory runs only the tests.

## Configuration

None. The languages are those of the browser, German or English; everybody else gets English.

## Operations

None of its own. The page says which version it is. A person who asks for help has the reference of the run in which something failed; it leads to everything about it in the evidence chain and in the logs.

## Security notes

- The files hold nothing about anybody and are the same for everybody. What people see comes from K01, with their session.
- No script can read the cookie of the session. The application never has a token.
- The browser gets no inline script or style and nothing from another address, so the content security policy of K01 can forbid both.
- An error shows its text for people and its reference, never what K01 says about it otherwise. An error is never taken for an empty result, and nothing is sent again by itself.
- After a fault of its own the application stops and says so.
