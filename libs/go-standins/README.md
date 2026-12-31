# go-standins

## Purpose

Plays systems outside of the platform, so that tests and the test installation need no real ones. Consumers: the tests of [k10-adapter](../../services/k10-adapter/README.md), and the outside world of the [stand](../../tools/stand/README.md).

| Package | What it is |
|---|---|
| `models` | A provider of models with three interfaces: that of OpenAI (`/chat/completions` as a stream, `/embeddings`, and `/rerank` as model servers have it), that of Anthropic (`/messages` as a stream), and that of AWS Bedrock (`/model/<model>/converse-stream`, whose events come in frames) |
| `site` | For Go tests: an address outside of the installation, with a certificate of an authority that exists only there. It is apart, so that a program that serves a stand-in does not get `testing` with it |

A stand-in is an `http.Handler` that always answers the same question in the same way. A further system gets a package of its own.

What `models` answers depends on the name of the model:

| Model | What it does |
|---|---|
| any other name | Says `You said: ` and the last message, word by word. With a schema it makes the smallest document that fits |
| `calls-tool` | Proposes a call of the first tool, with the smallest arguments |
| `hesitates` | Never accepts the call |
| `silent` | Says nothing more after its first word |
| `breaks-off` | Loses the connection after its first word |
| `status-<number>` | Refuses with this status and repeats the question in its message, as real providers do |

With `Teach` a program gives a model a skill: it writes documents from the messages of a call. What the model has not learned gets the smallest document. The [stand](../../tools/stand/README.md) has such a model, which answers from passages.

The path of a call decides about the interface. Over `/messages` a model thinks before it answers and does not show what; over `/converse-stream` it shows it. Its tokens are words. A vector has three numbers: the bytes of the text, its words, and 0.5. A score is the share of the words of the query that the document has. `Questions` returns every call as it came in, so that a test can look for what must not leave the installation. `Frame` makes a single frame of AWS Bedrock, for tests of what a provider can do wrong.

## Contracts

None. The interface is that of the real system, read from its public documentation.

## Run locally

Not a program.

## Test

`go test ./...` in this directory; no containers.

## Configuration

None. `New` gets the credential that the provider takes; without one it takes every call.

## Operations

None. No unit of an installation imports this library.

## Security notes

- Nothing here calls a real system, and no real credential belongs here: whoever starts a stand-in makes one up.
