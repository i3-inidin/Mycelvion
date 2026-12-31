# k01-web

## Purpose

The web application of K01: people work with the knowledge of their organisation in a browser. This unit is no program that runs in an installation, but a set of files; [`k01-access`](../k01-access/README.md) has them in its image and gives them out (`served_by` in `unit.json`). Design: [LLD](../../docs/components/K01-access/lld.md) 2.1, sign-in and session in its [part 4](../../docs/components/K01-access/lld-edge.md).

Built so far: the way to the sign-in and back, the end of a session, the change to another area, questions with their answers, the messages for the person, the halts for those who are responsible for them, and what people read when something does not work. A conversation is there until the person closes the application; opening an earlier one is not built yet, and its address says so. Tasks, incidents and requests about the own data are only told, not opened.

| Directory | What is in it |
|---|---|
| `src/domain` | What the application knows and does, without the browser and without React |
| `src/adapters` | K01 (`k01`) and the browser (`browser`), as the domain wants to see them |
| `src/views` | What people see, in React. A view shows the state of the domain and hands on what somebody does |
| `src/languages` | All texts, one file for each language |
| `build` | Makes the files that K01 gives out, and names the packages that are in the script |

## Contracts

| Contract | Version | Role |
|---|---|---|
| `k01.web.v1` | 0.15 | called: `getSession`, `glanceAtSession`, `continueSession`, `chooseArea`, `signOut`; `signIn` is opened by the browser |
| `k01.api.v1` | 0.20 | called: `startConversation`, `ask` (always as a stream), `myMessages`, `seenMessages`, `listHaltScopes`, `listHalts`, `getHalt`, `orderHalt`, `confirmHalt`, `releaseHalt` |
| `k01.errors.v1` | 0.11 | which text a person reads for which error |

## Run locally

`node build/build.ts <directory> <version>` writes the application into a directory. With a third argument it also writes there which packages of others are in the script; the image of K01 has this for the bill of materials. It works only together with K01, at the same address.

## Test

`tools/ci/check-typescript.sh services/k01-web` runs every check; `node --test` in this directory runs only the tests. The environment variable `TEST_BROWSER` names the program for those in `tests/browser`: the headless shell of Chrome in the version that belongs to `playwright-core`. Without it they fail.

In the browser, a stand-in for K01 (`tests/stand-in`) gives out the application, with the same content security policy, and answers it. The tests do what a person does and look for what a person sees, also with the keyboard alone. At every state they look for faults in accessibility, in light and dark colours, in a wide window and at 400 %. What a program cannot tell, such as whether a text can be understood, somebody has to look at. Other browsers than Chrome are not tested.

## Configuration

None. The languages are those of the browser, German or English; everybody else gets English.

## Operations

None of its own. The page says which version it is. A person who asks for help has the reference of the run in which something failed; it leads to everything about it in the evidence chain and in the logs.

## Security notes

- The files hold nothing about anybody and are the same for everybody. What people see comes from K01, with their session.
- No script can read the cookie of the session. The application never has a token.
- A page of somebody else can name the connection for a sign-in by a link. It counts only until there is a session, and a link on a web page replaces none. After that the tab keeps the connection that K01 names (`sessionStorage`), and nothing else about the person.
- The browser gets no inline script or style and nothing from another address, so the content security policy of K01 can forbid both.
- An error shows its text for people and its reference, never what K01 says about it otherwise. An error is never taken for an empty result, and nothing is sent again by itself, except the end of a session that nobody has confirmed.
- Questions, answers, sources and messages are shown as text, never as HTML. Only an address with `http` or `https` becomes a link, and never one that begins a sign-in at this installation; whoever can write into a source or a workflow could name anything there. The address in a message is shown in full.
- Questions, answers and messages are only in the memory of the page. They are gone when the session ends, in every tab, and when the person closes the page. What somebody has written and not sent goes with them.
- Nothing that the application does by itself keeps a session alive. Only what a person does counts, and `continueSession` belongs to one button.
- When the time of a session is over and K01 does not say within five seconds that it goes on, the application treats it as over, unless the person is just going on with it in this tab or in another one. Meanwhile nothing personal can be seen. It ends the session at K01 too before it says so. If K01 does not confirm that, the page says so, keeps the proof of the session in memory for this alone, and tries again when the connection or the person is back.
- Tabs tell each other only that something has changed or that K01 is asked to go on with the session, and ask K01 themselves. The worst that another page of this address can do with it is to hold the end on the page back for 30 seconds at a time, with nothing to be seen.
- After a fault of its own the application stops and says so.
