// The errors of the platform for TypeScript (interface catalogue 5, ADR-0042).

export { ALERTS, Catalogue, PERSON_MESSAGES, REACTIONS } from "./catalogue.ts";
export type { Alert, Details, Entry, PersonMessage, Reaction, Received } from "./catalogue.ts";
export { Problem, PROBLEM_CLASSES } from "./problem.ts";
export type { EvidenceRef, Hop, Origin, ProblemBody, ProblemClass } from "./problem.ts";
export { decodeProblem, NotAProblem, readProblem } from "./read.ts";
export type { Answer } from "./read.ts";
