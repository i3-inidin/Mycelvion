// Our contracts for TypeScript: checks of what they allow, and a client for their operations.

export { type Answer, Client, type Options, type StreamEvent } from "./client.ts";
export { Contract, Fault } from "./contract.ts";
export type { Operation, Parameter, Schemas } from "./contract.ts";
export { Failure, type FailureKind } from "./failure.ts";
