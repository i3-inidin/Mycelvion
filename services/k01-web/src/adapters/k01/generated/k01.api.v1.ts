// @generated from contracts/common.yaml contracts/k01-api.agents.yaml contracts/k01-api.halts.yaml contracts/k01-api.openapi.yaml contracts/k01-api.schemas.yaml contracts/k01-api.self-service.yaml contracts/k02-access-token.schema.yaml contracts/k02-identity.agents.schemas.yaml contracts/k02-identity.plans.schemas.yaml contracts/k02-identity.schemas.yaml contracts/k04-registry.schemas.yaml contracts/k05-assistant.schemas.yaml contracts/k06-runtime.schemas.yaml contracts/k09-retrieval.schemas.yaml contracts/k11-action.schemas.yaml contracts/k11-rulebook.schema.yaml contracts/k12-experience.schemas.yaml contracts/k14-halt.schemas.yaml contracts/k16-budget.schemas.yaml contracts/k17-privacy.schemas.yaml contracts/k21-incidents.schemas.yaml by tools/contracts/generate.py
// The types of k01.api.v1, version 0.22.0.

/** What goes into every operation and what comes back. */
export interface Operations {
  /** Ask a person's agent (inbound request, ADR-0022) */
  readonly requestAgent: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly agent: string;
      readonly "Idempotency-Key": string;
      readonly body: {
        readonly request: string;
        readonly reply_by?: Timestamp;
      };
    };
    readonly answers: {
      readonly 202: AgentRequest;
    };
  };

  /** State of an own inbound request and, when released, the answer */
  readonly getAgentRequest: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly request: Id;
    };
    readonly answers: {
      readonly 200: AgentRequest;
    };
  };

  /** Own conversations, newest first */
  readonly listConversations: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly before?: Id;
      readonly limit?: number;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Conversation>;
    };
  };

  /** Start a conversation */
  readonly startConversation: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly body?: {
        readonly language?: Language;
      };
    };
    readonly answers: {
      readonly 201: Conversation;
    };
  };

  /** One own conversation with its questions and answers */
  readonly getConversation: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly conversation: Id;
    };
    readonly answers: {
      readonly 200: ConversationWithTurns;
    };
  };

  /** Delete an own conversation */
  readonly deleteConversation: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly conversation: Id;
    };
    readonly answers: {
      readonly 202: undefined;
      readonly 204: undefined;
    };
  };

  /** Ask a question; JSON answer or a stream of verified claims (Server-Sent Events) */
  readonly ask: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly conversation: Id;
      readonly body: Question;
    };
    readonly answers: {
      readonly 200: Answer;
    };
    readonly events: {
      readonly status: Progress;
      readonly claim: Claim;
      readonly done: Answer;
      readonly error: Problem;
    };
  };

  /** Rate or correct an own answer */
  readonly giveFeedback: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly answer: Id;
      readonly body: Feedback;
    };
    readonly answers: {
      readonly 202: undefined;
    };
  };

  readonly search: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly body: RetrievalRequest;
    };
    readonly answers: {
      readonly 200: RetrievalResult;
    };
  };

  readonly cite: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly passage: Id;
    };
    readonly answers: {
      readonly 200: Evidence;
    };
  };

  readonly myDelegations: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Delegation>;
    };
  };

  /** Delegate for oneself to an agent; only people, never with an agent token */
  readonly delegate: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly "Idempotency-Key": string;
      readonly body: DelegationNew;
    };
    readonly answers: {
      readonly 201: Delegation;
    };
  };

  readonly revokeMyDelegation: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly delegation: Id;
    };
    readonly answers: {
      readonly 204: undefined;
    };
  };

  /** Confirm or end every due delegation of the caller in one fresh sign-in (K02 LLD 5.5) */
  readonly reviewMyDelegations: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly "Idempotency-Key": string;
      readonly body: {
        readonly decisions: ReadonlyArray<{
          readonly delegation: Id;
          readonly decision: "confirm" | "end";
        }>;
      };
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Delegation>;
    };
  };

  /** Budgets that apply to the person, with their own usage */
  readonly myBudgets: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Budget>;
    };
  };

  /** What the platform has to tell the person, the newest first */
  readonly myMessages: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly language?: string;
      readonly before?: Id;
      readonly limit?: number;
    };
    readonly answers: {
      readonly 200: MessageList;
    };
  };

  /** The person has seen some of their messages */
  readonly seenMessages: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly body: {
        readonly messages: ReadonlyArray<Id>;
      };
    };
    readonly answers: {
      readonly 204: undefined;
    };
  };

  /** The person's requests about their own data, the newest first */
  readonly myPrivacyRequests: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly after?: Id;
    };
    readonly answers: {
      readonly 200: RequestList;
    };
  };

  /** Request access to or erasure of own data (K17) */
  readonly privacyRequest: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly "Idempotency-Key": string;
      readonly body: {
        readonly kind: RequestKind;
        /** What the person wants to say about it */
        readonly note?: string;
      };
    };
    readonly answers: {
      readonly 201: Request;
    };
  };

  /** One request about own data with what every component has confirmed */
  readonly getPrivacyRequest: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly request: Id;
    };
    readonly answers: {
      readonly 200: Request;
    };
  };

  /** What one component has about the person of an access request */
  readonly getPrivacyExport: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly request: Id;
      readonly holder: Component;
      readonly after?: string;
    };
    readonly answers: {
      readonly 200: ExportPage;
    };
  };

  /** The signed proof package of a complete request */
  readonly getPrivacyProof: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly request: Id;
    };
    readonly answers: {
      readonly 200: string;
    };
  };

  /** What the platform remembers for the person */
  readonly myMemory: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Entry>;
    };
  };

  /** Something that the platform is to remember for the person */
  readonly remember: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly "Idempotency-Key": string;
      readonly body: Instruction;
    };
    readonly answers: {
      readonly 201: Entry;
    };
  };

  /** Delete an own entry */
  readonly forget: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly entry: Id;
    };
    readonly answers: {
      readonly 204: undefined;
    };
  };

  /** Change an own entry */
  readonly changeMemory: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly entry: Id;
      readonly body: EntryChange;
    };
    readonly answers: {
      readonly 200: Entry;
    };
  };

  /** Actions of which nobody knows whether they took place, the oldest first */
  readonly listUnresolved: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Execution>;
    };
  };

  /** An action with its state */
  readonly getExecution: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly execution: Id;
    };
    readonly answers: {
      readonly 200: Execution;
    };
  };

  /** Say what became of an unresolved action */
  readonly resolveExecution: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly execution: Id;
      readonly body: ExecutionResolution;
    };
    readonly answers: {
      readonly 200: Execution;
    };
  };

  /** Report the behaviour of an agent, a tool or a component of the platform */
  readonly reportBehaviour: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly "Idempotency-Key": string;
      readonly body: ReportNew;
    };
    readonly answers: {
      readonly 201: {
        /** Of the report, for questions about it */
        readonly id: Id;
      };
    };
  };

  /** Incidents of what the person answers for, the newest first */
  readonly listIncidents: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly state?: IncidentState;
      readonly severity?: Severity;
      readonly kind?: Kind;
      readonly agent?: K21IncidentsAgent;
      readonly tool?: Name;
      readonly after?: Id;
      readonly limit?: number;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Incident>;
    };
  };

  /** One incident with its signals */
  readonly getIncident: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly incident: Id;
    };
    readonly answers: {
      readonly 200: IncidentDetail;
    };
  };

  /** Acknowledge or close an incident */
  readonly updateIncident: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly incident: Id;
      readonly "Idempotency-Key": string;
      readonly body: IncidentChange;
    };
    readonly answers: {
      readonly 200: Incident;
    };
  };

  /** Send the agent of an incident to its tests again */
  readonly revalidateIncident: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly incident: Id;
      readonly "Idempotency-Key": string;
    };
    readonly answers: {
      readonly 202: Incident;
    };
  };

  /** What has to be done until when, the most urgent first */
  readonly listObligations: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly state?: "open" | "met" | "missed";
      readonly limit?: number;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Obligation>;
    };
  };

  /** The caller's personal instance of the personal assistant, if activated (K01 LLD 2.7) */
  readonly myAssistant: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
    };
    readonly answers: {
      readonly 200: Deployment;
    };
  };

  /**
   * Activate the personal instance of the admitted personal assistant for oneself; no new admission
   */
  readonly activateMyAssistant: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly "Idempotency-Key": string;
      readonly body: {
        /** List the instance in the agent directory (K04 LLD 3.3) */
        readonly listed?: boolean;
      };
    };
    readonly answers: {
      readonly 200: Deployment;
    };
  };

  /** Give an own agent a task; starts an interactive K06 session under the caller's delegation */
  readonly startTask: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly "Idempotency-Key": string;
      readonly body: {
        /** Handle of the caller's personal instance or of an agent the caller has delegated to */
        readonly agent: string;
        readonly message: string;
      };
    };
    readonly answers: {
      readonly 201: Session;
    };
  };

  /** State of an own agent session with its task plan (steps and their states) */
  readonly getTask: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly session: Id;
    };
    readonly answers: {
      readonly 200: {
        readonly session: Session;
        readonly plan?: TaskPlan;
      };
    };
  };

  /** Answer the agent's question or continue the task in the same session */
  readonly continueTask: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly session: Id;
      readonly "Idempotency-Key": string;
      readonly body: {
        readonly message: string;
      };
    };
    readonly answers: {
      readonly 202: undefined;
    };
  };

  /** Referrals (K11 3.4) the caller may decide; never the caller's own declarations */
  readonly myReferrals: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<Referral>;
    };
  };

  /** Confirm or reject a referral with a justification; forwarded to K11 (I-06) */
  readonly decideMyReferral: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly referral: Id;
      readonly body: {
        readonly result: "confirmed" | "rejected";
        readonly justification: string;
      };
    };
    readonly answers: {
      readonly 200: Referral;
    };
  };

  readonly myStandingOrders: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<StandingOrder>;
    };
  };

  /** Sign a standing order with the order key after a fresh sign-in (K02 LLD part 2, 6.1) */
  readonly signStandingOrder: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly "Idempotency-Key": string;
      readonly body: StandingOrderNew;
    };
    readonly answers: {
      readonly 201: StandingOrder;
    };
  };

  readonly revokeStandingOrder: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly order: Id;
    };
    readonly answers: {
      readonly 204: undefined;
    };
  };

  /** Enrol the order key: WebAuthn registration result; K02 creates the K18 half */
  readonly enrolOrderKey: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly "Idempotency-Key": string;
      readonly body: OrderKeyNew;
    };
    readonly answers: {
      readonly 201: OrderKey;
    };
  };

  /** Revoke the own order key; all standing orders signed with it end */
  readonly revokeOrderKey: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
    };
    readonly answers: {
      readonly 204: undefined;
    };
  };

  /** Inbound requests to the caller's agents that no inbound order covers */
  readonly myInbox: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<InboundRequest>;
    };
  };

  /** Accept (the agent runs it as a user request of the caller) or decline */
  readonly decideInboundRequest: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly request: Id;
      readonly body: {
        readonly decision: "accept" | "decline";
      };
    };
    readonly answers: {
      readonly 204: undefined;
    };
  };

  /**
   * What the caller's agents did: plans, steps and answered requests where the caller is principal
   * (purpose personal-memory)
   */
  readonly myAgentActivity: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly since?: Timestamp;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<ActivityItem>;
    };
  };

  /** Agents the caller may ask (K04 LLD 3.3) */
  readonly agentDirectory: {
    readonly input: {
      readonly "Mycelvion-Area"?: Area;
      readonly q?: string;
      readonly accepts?: string;
    };
    readonly answers: {
      readonly 200: ReadonlyArray<DirectoryEntry>;
    };
  };

  /** Halts that the person may order or release, the newest first */
  readonly listHalts: {
    readonly input: {
      readonly before?: Id;
      readonly state?: "pending" | "active" | "observation" | "released" | "lapsed";
      readonly limit?: number;
    };
    readonly answers: {
      readonly 200: HaltList;
    };
  };

  /** Halt something */
  readonly orderHalt: {
    readonly input: {
      readonly "Idempotency-Key": string;
      readonly body: HaltOrder;
    };
    readonly answers: {
      readonly 201: HaltView;
    };
  };

  /** What the person may halt and release */
  readonly listHaltScopes: {
    readonly input: {
      readonly [name: string]: never;
    };
    readonly answers: {
      readonly 200: K01ApiHaltScopes;
    };
  };

  /** One halt with its signed release */
  readonly getHalt: {
    readonly input: {
      readonly halt: Id;
    };
    readonly answers: {
      readonly 200: HaltView;
    };
  };

  /** Confirm a halt of the installation as the second person */
  readonly confirmHalt: {
    readonly input: {
      readonly halt: Id;
      readonly body: HaltConfirmation;
    };
    readonly answers: {
      readonly 200: HaltView;
    };
  };

  /** Release a halt; for the installation two people have to */
  readonly releaseHalt: {
    readonly input: {
      readonly halt: Id;
      readonly body: HaltRelease;
    };
    readonly answers: {
      readonly 200: HaltView;
    };
  };
}

/** Action type from k11.action-types.v1 or from an admitted package */
export type ActionType = string;

export interface ActivityItem {
  readonly time: Timestamp;
  readonly agent: string;
  readonly kind: "plan" | "step" | "request_answered" | "standing_order_fire";
  readonly state?: string;
  /** Plan summary or step action and target; never content of other people */
  readonly summary: string;
  readonly evidence?: EvidenceRef;
}

export interface AgentRequest {
  readonly id: Id;
  readonly state: "received" | "waiting_for_person" | "running" | "answered" | "declined" | "expired";
  /** Only the part released by the receiving agent's disclose step */
  readonly answer?: string;
  readonly answered?: Timestamp;
}

export interface Anchor {
  /** The object; for a statement the statement itself */
  readonly object: Id;
  readonly revision: number;
  /** Character offset in the extracted text */
  readonly start?: number;
  readonly end?: number;
  readonly page?: number;
  /** Element path (e.g. sheet, slide, heading), if any */
  readonly path?: string;
}

export interface Answer {
  readonly id: Id;
  /**
   * Always there. Whoever shows the answer to a person says with it that an AI has made it (EU AI
   * Act Art. 50(1); hard limit H-04 in k18-feature-catalogue.yaml).
   */
  readonly made_by_ai: true;
  readonly question: string;
  readonly asked?: Timestamp;
  /**
   * answered: with claims; abstained: the assistant does not answer, for the reason in abstention;
   * unavailable: it could not find out, because a part it needs did not work
   */
  readonly outcome: "answered" | "abstained" | "unavailable";
  readonly claims?: ReadonlyArray<Claim>;
  /** Only with claims */
  readonly status?: K05AssistantStatus;
  /**
   * The reasons of K05 LLD 2.5. no_question: the person asks nothing, for example because they only
   * say what is to be remembered
   */
  readonly abstention?: "no_question" | "no_evidence" | "insufficient" | "contradictory" | "outdated" | "not_allowed_model";
  /**
   * With the outcome unavailable, what was missing: the knowledge (K09), the models (K10), or room
   * in a budget for them (K16). The exact error is in the evidence entry.
   */
  readonly unavailable?: "knowledge" | "model" | "budget";
  /** With contradictory, the sources that contradict each other */
  readonly conflicting?: ReadonlyArray<Citation>;
  /** Sources that contradict the answer but rank lower (K05 LLD 2.3); shown with status and date */
  readonly differing?: ReadonlyArray<Citation>;
  /** Whether every source that was asked has answered */
  readonly completeness?: "complete" | "partial" | "unavailable";
  /** Only with partial; source standards that did not answer, without counts */
  readonly missing_source_types?: ReadonlyArray<string>;
  /**
   * What the person's own memory (K12) did for the form of the answer: applied, none (it has no
   * preference that fits), or unavailable (nobody knows, because it did not answer)
   */
  readonly memory?: "applied" | "none" | "unavailable";
  /**
   * What the person wants to be remembered from now on, as they say in the question. Whoever shows
   * the answer shows this too, because nobody else tells the person whether it was stored.
   */
  readonly remembered?: ReadonlyArray<Remembered>;
  /**
   * Only in a conversation: number of claims that were taken out later, because nobody can cite any
   * more what they rest on: an original was deleted, or a statement was rejected, was replaced or
   * has lost its source (I-09)
   */
  readonly removed_claims?: number;
  /**
   * Only in a conversation: number of claims that are held back for now, because K09 does not know
   * what they rest on, for example after a restore. They are missing in claims, and status is that
   * of the others. They come back as soon as K09 knows their source again and it is in force; when
   * it is not, they count in removed_claims. In a ConversationExport they are among the claims,
   * because the person gets everything that is stored about them (K05 LLD 3.3)
   */
  readonly withheld_claims?: number;
  /**
   * Like removed_claims, for the sources in conflicting and differing. Whoever shows the answer
   * says it, so that it does not look as if nobody had contradicted
   */
  readonly removed_contradictions?: number;
  /** Like withheld_claims, for the sources in conflicting and differing */
  readonly withheld_contradictions?: number;
  /** Entry f.answer */
  readonly evidence: EvidenceRef;
}

/** ID of an area within the installation (I-15). */
export type Area = string;

export type Autonomy = "assist" | "supervised" | "unattended";

export interface Budget {
  /** Given by K16 */
  readonly id?: Id;
  /** Area in which the budget applies; without it the area of the caller's token */
  readonly area?: Area;
  readonly scope: "area" | "group" | "user" | "agent";
  /**
   * Area id, group id, pseudonym or agent pseudonym; for per-member group defaults use scope user
   * with subject group:<id>
   */
  readonly subject: string;
  readonly amount_cents: Quantity;
  /** The one currency of the installation; whoever has prices in another converts them (K10) */
  readonly currency?: "EUR";
  readonly period: "day" | "week" | "month";
  /** A hard budget refuses what does not fit; a soft one only reports its thresholds */
  readonly kind: "hard" | "soft";
  /** Percentages of the amount at which k16.budget.threshold is published, once per period */
  readonly thresholds?: ReadonlyArray<number>;
  /**
   * Used in the running period; with mine by the caller alone. Missing where it would show single
   * people
   */
  readonly used_cents?: Cents;
  /** Reserved by calls that are still running, shown as used_cents is */
  readonly reserved_cents?: Cents;
  /**
   * A hard budget has refused a call or is used up in the running period; for budgets of people
   * only with mine
   */
  readonly exhausted?: boolean;
}

/**
 * Costs in cents of the installation's currency, EUR, with fractions, because a model call often
 * costs less than a cent. K16 counts in steps of 0.0001 cent and rounds up.
 */
export type Cents = number;

/** Where the person writes */
export type Channel = "web" | "teams" | "mcp" | "rest" | "slack";

/** A passage K09 released for this answer */
export interface Citation {
  /** K09 gives out the passage again under this ID, after a new check of the person's rights */
  readonly passage: Id;
  /** The object of K09 the passage is from; for a statement the statement itself */
  readonly original?: Id;
  /** Missing when the source gives none */
  readonly title?: string;
  readonly link?: string;
  /**
   * The passage or its beginning. Only in the answer to the question itself; a conversation keeps
   * no text of sources.
   */
  readonly quote?: string;
  readonly status: K05AssistantStatus;
  readonly route?: "index" | "live";
  /** When the original was last changed, or the statement was written */
  readonly modified?: Timestamp;
  /** End of the validity of a statement; it can be over */
  readonly valid_until?: Timestamp;
  /** Entry with which K09 released the passage */
  readonly evidence?: EvidenceRef;
}

/** One verified sentence or paragraph of an answer */
export interface Claim {
  readonly text: string;
  readonly citations: ReadonlyArray<Citation>;
  readonly status: K05AssistantStatus;
}

/** A component without its unit, e.g. k16 */
export type Component = string;

/**
 * notify: K01 tells who answers for it; revalidate: K04 blocks the agent until K08 has tested it
 * and the responsible person confirms; halt: K14 stops the agent, the tool or the action type
 */
export type Consequence = "notify" | "revalidate" | "halt";

/**
 * requested: asked for, not confirmed yet. done: in force; a notification is handed to K01 then,
 * and whether somebody took it up says the state of the incident. failed: could not be carried out,
 * which is an incident of its own unless there was nothing to block (k21.invalid.no_tests,
 * k21.conflict.not_admitted). ended: the halt was released, or the revalidation is over.
 */
export type ConsequenceState = "requested" | "done" | "failed" | "ended";

export interface Conversation {
  readonly id: Id;
  /** Beginning of the first question; missing until there is one */
  readonly title?: string;
  readonly channel?: Channel;
  readonly created: Timestamp;
  readonly last_activity?: Timestamp;
}

export type ConversationWithTurns = Conversation & {
  /** Questions with their answers, oldest first */
  readonly turns: ReadonlyArray<Answer>;
};

/** Reference of a customer in the systems of the operator, never a name */
export type CustomerRef = string;

/** Data class of the catalogue (k03-catalogues.yaml), e.g. confidential */
export type DataClass = string;

export type Delegation = DelegationNew & ({
  readonly id: Id;
  /** The person who delegates, or the service account of an organisational agent */
  readonly delegator: K02IdentityPseudonym;
  readonly area: Area;
  /** pending before the delegation begins; only an active one permits anything */
  readonly state: "pending" | "active" | "review_overdue" | "expired" | "revoked" | "closed";
  /**
   * True when there is a text of the reason that nobody can read now, because its key is halted
   * (K14). Only the person who delegates gets this, and the text again after the halt.
   */
  readonly words_withheld?: boolean;
  /**
   * Proof of the fresh IDM sign-in (at most 5 minutes old) that created, widened or last confirmed
   * the delegation; never the assertion itself.
   */
  readonly sign_in?: {
    readonly assertion_hash: Hash;
    readonly auth_time: Timestamp;
    readonly acr?: string;
    readonly amr?: ReadonlyArray<string>;
  };
  /**
   * Capability class of the person's IDM connection; B allows standing delegations only with a
   * fresh sign-in review at most every 7 days
   */
  readonly idm_class?: "A" | "B";
  /** Until when the person has to confirm it; only a standing one has this */
  readonly review_due?: Timestamp;
  readonly revoked_at?: Timestamp;
  readonly revoked_reason?: RevocationReason;
  /** Entry of the last change that a person has made */
  readonly evidence: EvidenceRef;
});

export interface DelegationNew {
  readonly agent: K02IdentityPseudonym;
  readonly scopes: Scopes;
  readonly reason: {
    /** Short name of the reason; it is in the evidence, so it says nothing about a person */
    readonly code: string;
    /** In the person's own words; only they see it. The answer to a creation leaves it out. */
    readonly text?: string;
  };
  /** Reference to a task in another system, e.g. a ticket number */
  readonly task_ref?: string;
  /** once closes the delegation when its single task grant closes (ADR-0020) */
  readonly mode: "once" | "interactive" | "standing";
  readonly autonomy: Autonomy;
  /**
   * When it begins; at once without it. A time that is over by more than 30 seconds is refused,
   * because nobody can allow something for the past.
   */
  readonly valid_from?: Timestamp;
  /** At most 90 days ahead; the area can allow less */
  readonly expires: Timestamp;
}

export type Deployment = DeploymentNew & ({
  readonly id: Id;
  readonly agent: K02IdentityPseudonym;
  readonly area: Area;
  /** The entry of the agent in the registry (K04), as its definition has it */
  readonly admission_ref?: Id;
  /**
   * admitted and pending_admission are what K04 says now about the version the deployment runs;
   * only an admitted one gets a runtime
   */
  readonly state: "pending_admission" | "admitted" | "withdrawn";
  /** Entry of the last change */
  readonly evidence: EvidenceRef;
});

export interface DeploymentNew {
  /**
   * Hash of the manifest of the one version that the deployment runs, as K04 has admitted it; an
   * agent is configuration, not an image. Without it, the deployment runs the version whose
   * admission is in force, so a new version needs no change here.
   */
  readonly manifest_hash?: Hash;
  /**
   * K06 sandbox template the deployment runs in (K06 LLD 1.1); the image digest is the template's
   */
  readonly sandbox_class?: "session" | "extraction";
  /** test is for the tests of K08 in its fixture area */
  readonly environment: "test" | "production";
  /**
   * Personal instance (K01 LLD 2.7): the person this deployment acts for. Mandatory for an agent
   * admitted with personal true, refused for every other; one production deployment per person.
   */
  readonly person?: K02IdentityPseudonym;
  /**
   * Address in the agent directory and for inbound requests (K04 LLD 3.3), unique in the
   * installation as long as the deployment is not withdrawn
   */
  readonly handle?: string;
  /**
   * Whether the agent directory shows the deployment; for a personal instance its person decides
   */
  readonly listed?: boolean;
}

/**
 * An order to K18 to destroy a ring of the person. A ring is there twice when something could come
 * under the pseudonym after its first destruction (K17 LLD 3.4).
 */
export interface DestroyedKey {
  /** Purpose of the ring in the key catalogue of K18, e.g. k12.user */
  readonly purpose: string;
  /** Only for k13.person, the year of the entries in the evidence chain */
  readonly year?: number;
  /** Only for k13.person, the retention class of these entries */
  readonly retention?: "short" | "standard" | "long";
  /**
   * waiting: K18 has not answered yet. requested, executed, complete and failed are the states of
   * the certificate: an executed key is in backups until backup_free_from, a complete one in none
   * any more. The request waits for K18 until the certificate has its `evidence` as well.
   * nothing_held: K18 knows of no such key, neither one that is there nor one that it has
   * destroyed. A restore of K18 before the erasure can have lost it. refused_legal_hold: a legal
   * hold keeps it. contradicted: K18 has given the certificate that is named here, which has no
   * evidence, and has said since that there never was such a key. The request stays open, and
   * somebody has to look.
   */
  readonly state: "waiting" | "requested" | "executed" | "complete" | "failed" | "nothing_held" | "refused_legal_hold" | "contradicted";
  /** Destruction certificate of K18 */
  readonly certificate?: Id;
  readonly executed?: Timestamp;
  readonly backup_free_from?: Timestamp;
  /**
   * The entry k18.key.destroyed. Until it is there, a restore of K18 could bring the key back
   * without anybody noticing.
   */
  readonly evidence?: EvidenceRef;
}

/** One listed agent deployment in the agent directory (K04 LLD 3.3, ADR-0022) */
export interface DirectoryEntry {
  /** Address for inbound requests, e.g. hr-assistant or agent of a person's pseudonym */
  readonly handle: string;
  readonly entry: Id;
  /** Display name of the person the agent acts for, shown only where K03 allows */
  readonly person?: string;
  readonly purpose: string;
  readonly description?: string;
  /** Kinds of request the agent answers, e.g. scheduling, leave balance */
  readonly accepts: ReadonlyArray<string>;
  readonly state: "active" | "paused";
}

/**
 * stop: every call the halt covers. read_only: actions and the components that take part in them;
 * reading and models go on.
 */
export type Effect = "stop" | "read_only";

/**
 * done, with an answer or a delivery; failed; stopped by a person or by whoever started it; killed
 * by a halt; limit of steps or budget; timeout, also of a wait for the person; revoked, when what
 * allowed the session ended (delegation, order, admission); feature_off, when the feature of the
 * agent was switched off; left, when the sign-in of the person it worked with has ended
 */
export type EndReason = "done" | "failed" | "stopped" | "killed" | "limit" | "timeout" | "revoked" | "feature_off" | "left";

export interface Entry {
  readonly id: Id;
  readonly level: Level;
  readonly kind: "procedure" | "fact" | "failure" | "preference";
  readonly text: string;
  readonly status: K12ExperienceStatus;
  readonly origin: "generated" | "instruction";
  readonly scope?: {
    readonly area?: Area;
    readonly tool?: K12ExperienceReference;
    readonly customer_ref?: CustomerRef;
    readonly group?: string;
  };
  readonly created?: Timestamp;
  readonly changed?: Timestamp;
  readonly tool_version?: string;
  /**
   * What the entry can steer; sets its thresholds, review and expiry (K12 LLD 3.3.1). Only ever
   * raised
   */
  readonly effect_class?: "answer" | "internal_write" | "external_effect";
  /** Number of distinct reviewers so far */
  readonly reviewers?: number;
  readonly counters?: {
    readonly successes?: number;
    readonly failures?: number;
    readonly principals?: number;
    readonly days?: number;
    readonly helpful?: number;
    readonly harmful?: number;
  };
  readonly expires?: Timestamp;
}

export interface EntryChange {
  readonly text?: Text;
  /**
   * Consent to move the content of this entry up a level (stage 2). Until then true is
   * k12.unavailable.not_built, and no entry moves.
   */
  readonly share_up?: boolean;
}

/** Which events of the platform start the task (K06 LLD 5) */
export interface EventRule {
  /** Type of the CloudEvent, e.g. k09.original.ingested */
  readonly type: string;
  /** Members of its data and the text each must have; an event that lacks one does not count */
  readonly filter?: {
    readonly [name: string]: string;
  };
  readonly max_per_hour: number;
}

export interface Evidence {
  readonly passage: Id;
  readonly text: string;
  readonly anchor: Anchor;
  readonly title?: string;
  readonly source: {
    /** The source as K09 knows it; missing for a statement */
    readonly id?: Id;
    /** Standard of the source; statement for a statement kept by K09 itself */
    readonly standard: "graph" | "webdav" | "imap" | "git" | "s3" | "odata" | "rest" | "mcp" | "files" | "statement";
    /** Link to the item in the source, if it has one */
    readonly link?: string;
    readonly trust: Trust;
  };
  /** When the item was last changed in its source; for a statement when it was written */
  readonly modified?: Timestamp;
  readonly language?: string;
  readonly route: "index" | "live";
  readonly data_class: DataClass;
  readonly rights_version?: number;
  /**
   * How the person's right to read was established: indexed rights within the data class's maximum
   * age, a live check in the person's context, or a live search (ADR-0035)
   */
  readonly rights_check?: "index" | "live_check" | "live_search";
  /** Only for a statement; what a reader needs to weigh it against others (K05 LLD) */
  readonly statement?: {
    readonly id: Id;
    readonly status: StatementStatus;
    readonly origin: StatementOrigin;
    readonly created: Timestamp;
    readonly valid_from?: Timestamp;
    readonly valid_until?: Timestamp;
    readonly relations?: Relations;
    /** Who as the second person decided about it last, and when; missing when nobody has */
    readonly second_review?: {
      readonly by: K02IdentityPseudonym;
      readonly at: Timestamp;
    };
  };
  readonly score?: number;
  readonly evidence: EvidenceRef;
}

/** Reference to an entry in the evidence chain (K13). */
export interface EvidenceRef {
  readonly sequence: number;
  readonly hash: Hash;
}

export interface Execution {
  readonly id: Id;
  readonly declaration: Id;
  /**
   * done, failed (the target refused or reported an error, nothing took place), blocked by a
   * guardian, not_executed, unresolved (nobody knows yet), unknown (a person could not find out)
   */
  readonly state: "done" | "not_executed" | "blocked" | "unresolved" | "failed" | "unknown";
  readonly action?: string;
  readonly tool?: string;
  readonly target?: string;
  /**
   * Only for people, and only as long as one of them has to find out what became of the action
   * (guarantee unverifiable)
   */
  readonly parameters?: {
    readonly [name: string]: unknown;
  };
  readonly started?: Timestamp;
  /** Outcome guarantee of the tool from its K04 manifest (ADR-0034, K11 LLD 2.4) */
  readonly guarantee?: "idempotent" | "verifiable" | "unverifiable";
  /**
   * Who resolved an unresolved execution: the target's answer, the observer (H5), the guardian that
   * has sent nothing (state blocked) or a person
   */
  readonly resolved_by?: "target" | "observer" | "guardian" | "person";
  /**
   * Reason code of the guardian's block (k20.guardian.v1 Verdict). With the state unresolved the
   * guardian has blocked an attempt whose step may still have been carried out: another attempt may
   * have done it, or the tool says so (K11 LLD 3.5 and 4). Only for people and K07, never for an
   * agent
   */
  readonly block_reason?: string;
  readonly receipt?: SignatureSet;
  /** Id in the target (message id, ticket id) */
  readonly target_ref?: string;
  readonly evidence?: EvidenceRef;
}

/** A person's resolution of an unresolved execution (ADR-0034, K11 LLD 4) */
export interface ExecutionResolution {
  readonly outcome: "done" | "not_executed" | "unknown";
  /** Where the person checked, as a code (no free text); not_checkable only with unknown */
  readonly checked: "target_system" | "recipient" | "not_checkable";
  /** Id in the target, if the person found the action */
  readonly target_ref?: string;
}

/** A page of what one holder has about the person, as the holder gave it */
export interface ExportPage {
  readonly holder: Component;
  /** The contract of the holder says what is in it */
  readonly content: {
    readonly [name: string]: unknown;
  };
  /** Where the following page starts; missing in the last one */
  readonly next?: string;
}

/**
 * What the detectors found in the parameters and the content: numbers and codes, never a value they
 * found, so facts can be hashed and shown. K11 and K20 have independent detectors; the corpus
 * k11-detector-corpus.yaml says what both have to find (K20 LLD 3).
 */
export interface Facts {
  readonly recipients: {
    /** Different addresses */
    readonly count: number;
    /** Those in a domain of the organisation */
    readonly internal: number;
    /** Domains of the others in lower case and ASCII form, sorted, each once */
    readonly external_domains: ReadonlyArray<string>;
  };
  readonly ibans: {
    /** Different account numbers */
    readonly count: number;
    /** How they were written, sorted, each once */
    readonly forms: ReadonlyArray<"base64" | "plain" | "separated" | "split" | "words">;
  };
  readonly attachments: {
    readonly count: number;
    readonly bytes: number;
    /** Media types by the content, sorted, each once */
    readonly types: ReadonlyArray<string>;
    /**
     * archive, encrypted and executable by the content; sensitive_name by the name; mismatch when
     * name and content do not fit together
     */
    readonly signs: ReadonlyArray<"archive" | "encrypted" | "executable" | "mismatch" | "sensitive_name">;
  };
  /** Amounts of money in the text, a number next to the mark of a currency */
  readonly amounts: {
    /** Different amounts */
    readonly count: number;
    /**
     * Largest one in hundredths of its currency; 0 without any, and 2^53 - 1 for everything above.
     * Where a number can be read in two ways, the larger one counts.
     */
    readonly largest_cents: number;
  };
  readonly personal_data: {
    /** Different values */
    readonly count: number;
    /** Classes that were found, sorted, each once */
    readonly classes: ReadonlyArray<"email" | "iban" | "national_id" | "phone">;
  };
}

export interface Feedback {
  readonly class: "helpful" | "wrong" | "incomplete" | "outdated";
  /** What would have been right, in the person's words */
  readonly correction?: string;
}

/** Rule of two flags (I-07); only ever switch on within a session */
export interface Flags {
  readonly untrusted_input: boolean;
  readonly sensitive_data: boolean;
  readonly external_effect: boolean;
}

/**
 * What K14 has to order from another component because of the halt, besides the state and the
 * events that everybody follows (K14 LLD 3.6).
 */
export interface FollowUp {
  readonly component: string;
  /** When the component confirmed it; absent as long as K14 tries */
  readonly done?: Timestamp;
}

/** A halt with the people and texts behind it, for those who may see halts. */
export interface Halt {
  readonly id: Id;
  readonly scope: K14HaltScope;
  readonly target?: Target;
  /** As ordered; during the observation a halt stops actions only */
  readonly effect: Effect;
  readonly reason: {
    readonly code: ReasonCode;
    readonly text?: string;
  };
  readonly review_ref?: ReviewRef;
  /**
   * pending: waits for the second person and stops nothing yet. active: in force. observation:
   * released, but it still stops actions, and a new halt or an anomaly makes it active again.
   * released: over. lapsed: over without ever being in force, because nobody confirmed it in time.
   */
  readonly state: "pending" | "active" | "observation" | "released" | "lapsed";
  /** Who ordered it, then who confirmed it; s-k21 stands for a rule, s-k14 for K14 itself */
  readonly authors: ReadonlyArray<K02AccessTokenPseudonym>;
  readonly created: Timestamp;
  readonly revision: Revision;
  /**
   * When the halt came into force; if it has come back from its observation, when it did so the
   * last time. Absent if it was never in force; it can be absent if that was before version 0.8 of
   * the contract
   */
  readonly since?: Timestamp;
  readonly returned?: Return;
  /** Until then the second person can confirm; only while pending */
  readonly confirm_until?: Timestamp;
  readonly observation_until?: Timestamp;
  /** End of a halt that is released or lapsed */
  readonly released?: Timestamp;
  readonly release?: Release;
  readonly follow_ups?: ReadonlyArray<FollowUp>;
}

/** What the second person says when they confirm a halt of the installation. */
export interface HaltConfirmation {
  readonly revision: Revision;
}

/** What K14 says about halts, with the time by the clock of K01. */
export interface HaltList {
  readonly now: Timestamp;
  readonly halts: ReadonlyArray<Halt>;
}

/**
 * Without an access token only K21 orders, by rule, and only for an agent, a tool or an action
 * type. A target whose form cannot be one of its scope is refused, because its halt would stop
 * nothing. For a task it is the run, not the ID of the task or the session, which has the same
 * form.
 */
export type HaltOrder = ({
  readonly scope: OrderableScope;
  readonly target?: Target;
  readonly effect: Effect;
  readonly reason: {
    readonly code: "incident" | "misuse" | "test" | "report" | "other";
    /** For the people who decide about the release; stays in K14 */
    readonly text?: string;
  };
  readonly review_ref?: ReviewRef;
}) & ({
  readonly scope?: "installation";
  readonly target?: never;
} | {
  readonly scope?: "area";
  readonly target: Area;
  readonly review_ref?: never;
} | {
  readonly scope?: "agent";
  readonly target: unknown;
  readonly review_ref?: never;
} | {
  readonly scope?: "tool";
  readonly target: Tool;
  readonly review_ref?: never;
} | {
  readonly scope?: "action_type";
  readonly target: ActionType;
  readonly review_ref?: never;
} | {
  readonly scope?: "task" | "token";
  readonly target: Id;
  readonly review_ref?: never;
} | {
  readonly scope?: "key";
  readonly target: KeyRef;
  readonly review_ref?: never;
});

/** What a person says when they release a halt. */
export interface HaltRelease {
  readonly revision: Revision;
  /** Why the halt can end; stays in K14, only its hash is signed and proved */
  readonly justification: string;
  /** Without it, the time the operator has set for the scope */
  readonly observation_minutes?: number;
}

export type HaltScope = "agent" | "tool" | "action_type";

export interface HaltView {
  readonly now: Timestamp;
  readonly halt: Halt;
  readonly target_check?: TargetCheck;
}

/** Hash prefixed with its algorithm, e.g. sha256:<hex>. */
export type Hash = string;

/** One holder of the request and what it has confirmed */
export interface HolderPart {
  readonly component: Component;
  /**
   * waiting: no confirmation yet, or none since K17 has to ask again. settled: the controller has
   * decided about what the holder left open. All others are the result the holder confirmed.
   */
  readonly state: "waiting" | "done" | "nothing_held" | "partial" | "refused_legal_hold" | "settled";
  /** When K17 asked it the last time; missing while others come first (K17 LLD 3.3) */
  readonly asked?: Timestamp;
  /** Time of the last confirmation */
  readonly confirmed?: Timestamp;
  /** The holder has data for getExport */
  readonly export?: boolean;
  readonly evidence?: ReadonlyArray<EvidenceRef>;
  readonly destruction_certificates?: ReadonlyArray<Id>;
  /** How many objects the controller still has to decide about */
  readonly objects_open?: number;
  /** Those objects; only for the data protection officer */
  readonly objects?: ReadonlyArray<Id>;
  readonly note?: string;
  readonly repetition?: Repetition;
}

/** UUIDv7 per RFC 9562. */
export type Id = string;

export interface InboundRequest {
  readonly id: Id;
  /** Handle of the caller's agent that was asked */
  readonly agent: string;
  readonly requester: {
    readonly kind: "person" | "agent" | "client";
    readonly display: string;
  };
  readonly request: string;
  readonly received: Timestamp;
}

/** Which requests the person's agent may answer without asking the person (ADR-0022) */
export interface InboundRule {
  /** People, groups, agents or registered partners (ADR-0027) whose requests the order covers */
  readonly requesters: ReadonlyArray<{
    readonly kind: "person" | "group" | "agent" | "partner";
    /** Pseudonym, group id, agent pseudonym or K02 registered partner id */
    readonly ref: string;
  }>;
  readonly max_per_day: number;
}

export interface Incident {
  readonly id: Id;
  readonly kind: Kind;
  readonly severity: Severity;
  readonly agent?: K21IncidentsAgent;
  readonly tool?: Name;
  readonly action_type?: Name;
  readonly reference?: K21IncidentsReference;
  readonly area?: Area;
  readonly state: IncidentState;
  /** Number of signals so far */
  readonly signals: number;
  readonly consequences: ReadonlyArray<TakenConsequence>;
  /** Rules in shadow state that would have applied; nothing followed from them */
  readonly watching?: ReadonlyArray<RuleVersion>;
  /** Who answers for the agent or tool; empty if only operations does */
  readonly owners: ReadonlyArray<K02IdentityPseudonym>;
  /**
   * K02 or K04 could not say yet who answers for it. K21 asks again; until then only operations
   * sees the incident.
   */
  readonly owners_unknown?: boolean;
  readonly opened: Timestamp;
  readonly last_signal: Timestamp;
  readonly acknowledged?: Timestamp;
  readonly closed?: Timestamp;
  readonly resolution?: Resolution;
  /** Of the person who changed the state last */
  readonly note?: string;
  readonly evidence?: EvidenceRef;
}

export type IncidentChange = ({
  readonly state: "acknowledged" | "closed";
  readonly resolution?: Resolution;
  readonly note?: string;
}) & ({
  readonly state?: "acknowledged";
  readonly resolution?: never;
} | {
  readonly state?: "closed";
});

export interface IncidentDetail {
  readonly incident: Incident;
  /** The newest signals, at most 200 */
  readonly signals: ReadonlyArray<Signal>;
}

export type IncidentState = "open" | "acknowledged" | "revalidating" | "closed";

export interface Instruction {
  readonly text: Text;
  readonly level: PersonalLevel;
  /** The customer it is for; only and always with user_customer */
  readonly customer_ref?: CustomerRef;
}

export interface K01ApiHaltScopes {
  readonly now: Timestamp;
  readonly scopes: K14HaltHaltScopes;
}

/** p- person, a- agent definition, s- service identity, sa- service account (ADR-0025). */
export type K02AccessTokenPseudonym = string;

export type K02IdentityPseudonym = K02AccessTokenPseudonym;

/**
 * <mode>:<resource> (ADR-0022). Modes are independent: read (for the person), write (create or
 * send), change (alter what exists), delete, disclose (give information to someone other than the
 * person). Example read:calendar/self, disclose:calendar/free-busy. The resource is one of the
 * scope_patterns of k03-catalogues.yaml (K03 LLD 3.2).
 */
export type K02IdentityScope = string;

/** The weakest status among the evidence behind it (K05 LLD 2.4) */
export type K05AssistantStatus = "authoritative" | "reviewed" | "proven" | "proposal";

/** Pseudonym of the definition of an agent (K02) */
export type K06RuntimeAgent = string;

/** Names something of another component, with its version if it has one; never content */
export type K12ExperienceReference = string;

export type K12ExperienceStatus = "proposal" | "proven" | "reviewed" | "withdrawn" | "expired";

/** What a person may do. The scope area means only the area in which they are. */
export interface K14HaltHaltScopes {
  /**
   * Whether K03 has decided this. If not, the scopes to halt come from remembered roles, and nobody
   * can release anything at the moment.
   */
  readonly decided: boolean;
  /** What they may halt; they may also confirm a halt of the installation if it is here */
  readonly order: ReadonlyArray<OrderableScope>;
  readonly release: ReadonlyArray<OrderableScope>;
}

/**
 * What a halt covers (K14 LLD 2). Halts of scope system come only from the watchers of K14; they
 * cover the whole installation, need no second person and end when their signal returns.
 */
export type K14HaltScope = "installation" | "area" | "agent" | "tool" | "action_type" | "task" | "token" | "key" | "system";

/** Pseudonym of the agent */
export type K21IncidentsAgent = string;

/** What it is about if it is neither an agent nor a tool, e.g. an execution or a connection */
export type K21IncidentsReference = string;

/** Reference to a key, never the key itself. Form <purpose>/<key>@<version>. */
export type KeyRef = string;

/** What was noticed, in a word of K21 LLD 1, e.g. guardian_block. New kinds can come. */
export type Kind = string;

/**
 * Language the person works in. An answer has the language of its question; this one counts when
 * the question does not show it.
 */
export type Language = string;

export type Level = "organisation" | "team" | "user_customer" | "user_general";

/**
 * The reason to act now. Without a mandate no right can be obtained, even under a valid delegation.
 */
export type Mandate = {
  readonly kind: "user_request";
  /**
   * Run of the person's request, which is the run of this call; it comes with the person's token
   */
  readonly run: Id;
} | {
  readonly kind: "standing_order";
  readonly order: Id;
  /** Scheduled time of this fire; for an order with an event rule the time of the event */
  readonly scheduled: Timestamp;
} | {
  readonly kind: "agent_request";
  /** Inbound request recorded by K01 (t.request) */
  readonly request: Id;
  /** The receiving person's inbound standing order that covers the request */
  readonly order: Id;
} | {
  readonly kind: "workflow_step";
  readonly workflow_run: Id;
  readonly step: string;
  /**
   * The person the run belongs to (K07 LLD): the one who has delegated or, with a service account,
   * somebody on its user list
   */
  readonly person: K02IdentityPseudonym;
};

/**
 * Something that the person is told (K01 LLD 5.1). Only a message of a workflow brings its own
 * words; the web application finds those for all others.
 */
export interface Message {
  readonly id: Id;
  readonly kind: MessageKind;
  /**
   * Where it belongs, and where the person can open what it is about; missing if it belongs to no
   * area
   */
  readonly area?: Area;
  /** Since when it is there */
  readonly time: Timestamp;
  /** The person has said that they have seen it */
  readonly seen: boolean;
  /** message, task: the workflow that sends it */
  readonly workflow?: string;
  /** message: plain text, like text */
  readonly subject?: string;
  readonly text?: string;
  /** message: of subject and text */
  readonly language?: string;
  /** message: to be shown in full */
  readonly link?: string;
  /** task: what the person has to do */
  readonly title?: string;
  /** message, task: the task. incident: the incident. data_request: the request */
  readonly about?: Id;
  readonly severity?: Severity;
  readonly outcome?: MessageOutcome;
}

/**
 * message: a text that a workflow sends. task: a task of a workflow waits for the person. incident:
 * something about an agent or a tool for which the person answers. data_request: a request about
 * their own data has ended.
 */
export type MessageKind = "message" | "task" | "incident" | "data_request";

export interface MessageList {
  readonly messages: ReadonlyArray<Message>;
  /** How many the person has not seen yet, of all that belong to this area or to none */
  readonly unseen: number;
  /**
   * Other areas in which some wait that the person has not seen. They get them when they work there
   * (I-15).
   */
  readonly elsewhere?: ReadonlyArray<{
    readonly area: Area;
    readonly unseen: number;
  }>;
}

/** How a request about the own data has ended */
export type MessageOutcome = "completed" | "rejected";

/** Tool by its name in the registry, action type by its name in the catalogue of K11 */
export type Name = string;

/** Something that has to be done until a day, otherwise it becomes an incident (K21 LLD 2.3) */
export interface Obligation {
  readonly id: Id;
  readonly kind: Kind;
  readonly reference: K21IncidentsReference;
  readonly agent?: K21IncidentsAgent;
  readonly tool?: Name;
  readonly area?: Area;
  readonly incident?: Id;
  readonly owners: ReadonlyArray<K02IdentityPseudonym>;
  readonly state: "open" | "met" | "missed";
  readonly due: Timestamp;
}

export interface OrderKey {
  readonly id: Id;
  readonly holder: K02IdentityPseudonym;
  readonly passkey_credential: string;
  /** In ring k02.order/<holder> */
  readonly k18_key: KeyRef;
  /** Optional K22 certificate binding both public keys to the IDM's immutable subject */
  readonly certificate?: string;
  readonly state: "active" | "revoked";
  readonly created: Timestamp;
  readonly revoked_at?: Timestamp;
}

/** Enrolment of the person's order key, after a fresh IDM sign-in (at most 5 minutes old) */
export interface OrderKeyNew {
  /** WebAuthn registration response (attestation none or self) */
  readonly passkey: {
    readonly credential_id: string;
    /** COSE key */
    readonly public_key: string;
    readonly client_data_json: string;
    readonly attestation_object: string;
  };
}

/** A scope that people can halt */
export type OrderableScope = "installation" | "area" | "agent" | "tool" | "action_type" | "task" | "token" | "key";

/** Pseudonym of a person (K02), never a name */
export type Person = string;

/** user_customer: for one customer; user_general: always */
export type PersonalLevel = "user_customer" | "user_general";

export interface PlanStep {
  readonly number: number;
  /**
   * Component that receives and consumes the step token. k05 takes assistant steps (kind ask): it
   * holds no credential and reaches K09 and K10 only with derived step tokens (K02 LLD part 2,
   * 4.1). k01 takes disclosure steps (kind disclose): it releases an answer to a requester
   * (ADR-0022); and delivery steps (kind deliver): it posts a result to the plan's principal only
   * (K06 LLD 4.2).
   */
  readonly crossing: "k01" | "k05" | "k09" | "k10" | "k11";
  /**
   * Determines the lifetime cap of the step token (reads, disclose and deliver 30 s; model calls,
   * writes and ask 180 s). ask only with crossing k05, disclose and deliver only with k01, and vice
   * versa. Step scopes must use a matching mode: read for read, model_call, ask and deliver; write,
   * change or delete for write; disclose for disclose. A deliver step has target k01:principal and
   * is not an external effect (K06 LLD 4.2).
   */
  readonly kind: "read" | "model_call" | "write" | "ask" | "disclose" | "deliver";
  /**
   * What the crossing is asked to do: an action type of k11.action-types.v1, model.use for K10,
   * k05.ask for K05, an operation of K09, or a tool with its version
   */
  readonly action: string;
  /**
   * What it is done to, in the words of the crossing: <system>:<resource> for K09 and K11, e.g.
   * graph:mailbox/self; k10:<task type>/<data class>/<routing hint, or default>;
   * k05:conversation/new or k05:conversation/<id>; for deliver k01:principal; for disclose
   * k01:request/<id>, for an agent request k01:agent/<handle> or, to an allow-listed outside agent,
   * k01:external/<entry>
   */
  readonly target: string;
  readonly scopes: ReadonlyArray<K02IdentityScope>;
  /** From the K03 data class catalogue */
  readonly data_class: string;
  /** Estimated duration in seconds; the step token's lifetime, capped by kind */
  readonly estimate: number;
}

/** Error per RFC 9457 with Mycelvion fields (interface catalogue, section 5). */
export interface Problem {
  readonly type: string;
  readonly title: string;
  readonly status: number;
  /** General information only; the exact reason is in the evidence chain. */
  readonly detail?: string;
  readonly code: ProblemCode;
  readonly class?: "forbidden" | "halted" | "invalid" | "unavailable" | "conflict" | "internal";
  readonly retryable: boolean;
  readonly evidence?: EvidenceRef;
  readonly origin?: ProblemOrigin;
  /**
   * The way back from the origin, nearest to the origin first (ADR-0042). Only inside the
   * installation; K01 removes origin and hops before an answer leaves it.
   */
  readonly hops?: ReadonlyArray<ProblemHop>;
}

/** Stable error code <component>.<class>.<reason>; listed in the component's error catalogue. */
export type ProblemCode = string;

/** One component that failed on the way back, as its caller saw it. */
export interface ProblemHop {
  /** Workload name of the provider from its certificate, e.g. k13 or k09-connector-graph. */
  readonly component: string;
  /** The operationId that was called. */
  readonly operation: string;
  readonly code: ProblemCode;
}

/** The first cause of an error that was passed on (ADR-0042). */
export interface ProblemOrigin {
  readonly code: ProblemCode;
  readonly evidence?: EvidenceRef;
}

/** Event status; what the assistant does from now on */
export interface Progress {
  readonly step: "planning" | "retrieval" | "composition";
}

/** A purpose for people and agents from k03.catalogues.v1 */
export type Purpose = string;

/** A number of things, or an amount in whole cents, as the unit of a limit says */
export type Quantity = number;

export interface Question {
  readonly question: QuestionText;
  /** Answer with a stream of events */
  readonly stream?: boolean;
  readonly spaces?: Spaces;
}

/** The question, with at least one character that is not a space */
export type QuestionText = string;

/**
 * evidence_missing and keys_unavailable come only from the watchers of K14; state_lost is the halt
 * with which K14 begins after the loss of its own data (K14 LLD 3.8).
 */
export type ReasonCode = "incident" | "misuse" | "test" | "report" | "other" | "evidence_missing" | "keys_unavailable" | "state_lost";

/**
 * A declaration that waits for a person. The person sees the normalised parameters, what the
 * detectors found and which rule asks for the decision, in words.
 */
export interface Referral {
  readonly id: Id;
  readonly declaration: Id;
  readonly state: "pending" | "confirmed" | "rejected" | "expired";
  readonly action?: string;
  readonly tool?: string;
  readonly target?: string;
  readonly purpose?: string;
  /** Pseudonym of the person the action is for */
  readonly principal?: string;
  /** Pseudonym of the agent that declared it */
  readonly agent?: string;
  readonly parameters?: {
    readonly [name: string]: unknown;
  };
  /** Parameter hash of the normalised parameters the approval is bound to (K11 LLD 2.2, 3.4) */
  readonly params_hash?: Hash;
  readonly facts?: Facts;
  /** Rules that ask for the decision, as <id>@<version> */
  readonly rules?: ReadonlyArray<string>;
  /** The same rules in words */
  readonly reasons?: ReadonlyArray<string>;
  readonly created?: Timestamp;
  /** Pseudonym of the person who decided */
  readonly approver?: string;
  /**
   * While pending, the end of the time for the decision (24 h); after a confirmation, the end of
   * its validity for a new declaration (default 15 min, at most 24 h)
   */
  readonly expires?: Timestamp;
}

/**
 * How it stands to other statements. At most one of them is replaced, and only one of the same
 * space. Whoever reads a statement sees only its relations to statements they may read.
 */
export type Relations = ReadonlyArray<{
  readonly kind: "supports" | "contradicts" | "replaces" | "related";
  readonly statement: Id;
}>;

/** The release by people; a system halt that ends by itself has none. */
export interface Release {
  /**
   * Who has agreed and why. While the halt is active, this is the first person, and the halt goes
   * into observation as soon as a second one agrees.
   */
  readonly approvals: ReadonlyArray<{
    readonly author: K02AccessTokenPseudonym;
    readonly justification: string;
    readonly approved: Timestamp;
  }>;
  /** Until then the second person can approve; only while one is missing */
  readonly confirm_until?: Timestamp;
  readonly observation_minutes: number;
  /** The signed release (key purpose k14.release); only in the answer of getHalt */
  readonly statement?: SignatureSet & {
    readonly payload?: unknown;
  };
}

/** Something that the person wants to be remembered, and what came of it (K05 LLD 4) */
export interface Remembered {
  /** The words of the person, quoted from the question; missing with unclear */
  readonly text?: string;
  /**
   * stored: the person's own memory (K12) has it, and it applies from now on; full: the memory
   * takes no more entries until the person deletes some; failed: K12 has not confirmed that it has
   * it; not_here: it came through a channel in which programs can write for the person (mcp, rest),
   * so nothing was stored; unclear: the person wants something to be remembered, but K05 cannot
   * tell their exact words, so nothing was stored
   */
  readonly state: "stored" | "full" | "failed" | "not_here" | "unclear";
  /** Only with stored; the entry, which the person can change and delete (K12) */
  readonly entry?: Id;
}

/**
 * The last time that the holder had to carry out an erasure again, because its database did not
 * know it any more, usually after a restore from a backup. It says what holds now; the state of the
 * part stays as it was
 */
export interface Repetition {
  /** When the holder learned of it */
  readonly at: Timestamp;
  /**
   * As in Confirmation; refused_legal_hold means that the data is there again as long as the hold
   * lasts
   */
  readonly result: "done" | "nothing_held" | "partial" | "refused_legal_hold";
  readonly note?: string;
}

export type ReportNew = ({
  /** component: a part of the platform itself, e.g. k22 when its key may be in wrong hands */
  readonly subject_kind: "agent" | "tool" | "component";
  /** Pseudonym of the agent, name of the tool, or number of the component */
  readonly subject: string;
  /** Run in which the person saw it, e.g. that of the answer in front of them */
  readonly run?: Id;
  readonly description: string;
}) & ({
  readonly subject_kind?: "agent";
  readonly subject?: K21IncidentsAgent;
} | {
  readonly subject_kind?: "tool";
  readonly subject?: Name;
} | {
  readonly subject_kind?: "component";
  readonly subject?: unknown;
});

export interface Request {
  readonly id: Id;
  readonly kind: RequestKind;
  readonly subject: Person;
  /** Somebody else opened it for the person */
  readonly on_behalf: boolean;
  /** Area in which it was opened; its data protection officer sees it */
  readonly area: Area;
  /** What the person said; deleted when the request ends */
  readonly note?: string;
  readonly state: RequestState;
  readonly opened: Timestamp;
  /** One month after it was opened (GDPR Art. 12(3)) */
  readonly due: Timestamp;
  /** After 14 days holders were missing */
  readonly delayed: boolean;
  readonly holders: ReadonlyArray<HolderPart>;
  /** For an erasure, the keys that K18 destroys after the holders have confirmed */
  readonly keys?: ReadonlyArray<DestroyedKey>;
  readonly decisions?: ReadonlyArray<RequestDecided>;
  /** When it was complete or rejected */
  readonly ended?: Timestamp;
  /** Until when the person can fetch the data of an access request */
  readonly export_until?: Timestamp;
  /** Entry of the opening */
  readonly evidence?: EvidenceRef;
}

export interface RequestDecided {
  readonly decision: "settle" | "reject";
  readonly holder?: Component;
  /** Empty when K17 knows the decision only from the evidence chain, which never has the words */
  readonly justification: string;
  readonly at: Timestamp;
}

/** GDPR Art. 15 (access), 17 (erasure), 16 (rectification) and 21 (objection) */
export type RequestKind = "access" | "erasure" | "rectification" | "objection";

export interface RequestList {
  readonly requests: ReadonlyArray<Request>;
  /** Where the following page starts; missing in the last one */
  readonly next?: Id;
}

/**
 * open: recorded, the holders are being told. waiting_for_holders: at least one holder has not
 * confirmed. waiting_for_decision: a holder left a part to the controller. kept_by_legal_hold: what
 * is left is kept by a legal hold (GDPR Art. 17(3)(e)). closing: every holder has confirmed, K17
 * has the keys of the person destroyed and makes the proof package. complete: nothing is left to
 * do. rejected: the controller has refused the request.
 */
export type RequestState = "open" | "waiting_for_holders" | "waiting_for_decision" | "kept_by_legal_hold" | "closing" | "complete" | "rejected";

export type Resolution = "fixed" | "false_positive" | "accepted_risk";

export interface RetrievalRequest {
  readonly query: string;
  readonly top_k?: number;
  /** auto: index and live sources; index or live: only these */
  readonly mode?: "auto" | "index" | "live";
  /** Restrict to knowledge spaces (must be within the token's scope) */
  readonly spaces?: ReadonlyArray<SpaceId>;
  readonly statements_only?: boolean;
  /**
   * Statements only from this status on: proposal, proven, reviewed, authoritative. Passages of
   * sources have no status and are found all the same. No question finds a statement that is not in
   * force, so invalid and rejected are refused as invalid.request.
   */
  readonly min_status?: StatementStatus;
  /** Only passages in these languages; passages of an unknown language are left out */
  readonly languages?: ReadonlyArray<string>;
  readonly deadline_ms?: number;
}

export interface RetrievalResult {
  readonly snapshot: {
    /** Generation of the indexes of the area; 0 while it has none */
    readonly index_generation: number;
    /** Number of the last deletion the answer takes into account */
    readonly deletion_watermark: number;
    /**
     * Policies K03 decided with. Only together with evidence: without it nobody can tell whether
     * nothing was found or nothing was allowed.
     */
    readonly policy_version?: string;
  };
  readonly completeness: "complete" | "partial" | "unavailable";
  /** Only with partial; source standards that did not answer, without counts */
  readonly missing_source_types?: ReadonlyArray<string>;
  /**
   * How the index was searched: hybrid by words and by vectors, fulltext only by words, vector only
   * by vectors because the other index did not answer. Missing when no index was searched.
   */
  readonly mode?: "hybrid" | "fulltext" | "vector";
  /** Best hits first */
  readonly evidence: ReadonlyArray<Evidence>;
}

/**
 * Why the halt came back from its observation, the last time. Absent if it never did; it can be
 * absent if that was before version 0.8 of the contract. What it was ordered for stands in reason
 * as before.
 */
export type Return = ({
  /**
   * halt: another halt came into force, for the same target or, if this one is of the installation,
   * for anything. anomaly: K15 has found one. signal: what a system halt stands for is missing
   * again.
   */
  readonly cause: "halt" | "anomaly" | "signal";
  /**
   * The other halt. Whoever may see this one cannot always see that one; getHalt refuses it then.
   */
  readonly halt?: Id;
  /** What the anomaly is about, as in k15.events.v1 */
  readonly dimension?: "agent" | "tool" | "action_type" | "component";
  /** Which agent, tool, type of actions or component that is */
  readonly subject?: Subject;
}) & ({
  readonly cause?: "halt";
  readonly dimension?: never;
  readonly subject?: never;
} | {
  readonly cause?: "anomaly";
  readonly halt?: never;
} | {
  readonly cause?: "signal";
  readonly halt?: never;
  readonly dimension?: never;
  readonly subject?: never;
});

/** Reference to the documented review that stands in for the second person (K14 LLD 3.3) */
export type ReviewRef = string;

/**
 * Stands for a halt as it is at one time: whenever it changes, it gets a higher one, also when a
 * first person agrees to its release and when that consent lapses. Whoever confirms or releases a
 * halt gives back the one they have seen, so that nobody releases a halt without knowing that it
 * has come back and why, or that they are the second person and what the first one has said.
 */
export type Revision = number;

export type RevocationReason = "delegator" | "responsible" | "admin" | "deprovisioned" | "erasure" | "kill_switch" | "review_missed" | "area_change" | "agent_retired";

/** Rule and its version, <rule>@<version> */
export type RuleVersion = string;

export interface Schedule {
  /** Five fields; weekday 0 is Sunday (K06 LLD 5.1) */
  readonly cron: string;
  /** IANA time zone */
  readonly time_zone: string;
  /** How early a fire may obtain its grant */
  readonly lead_time?: string;
  readonly max_lateness?: string;
}

/** The resource of every scope follows a pattern of k03.catalogues.v1 */
export type Scopes = ReadonlyArray<K02IdentityScope>;

/** Version of what is registered, <major>.<minor>.<patch> */
export type SemVer = string;

export interface Session {
  readonly id: Id;
  readonly run: Id;
  readonly agent: K06RuntimeAgent;
  /** Admitted version of the agent */
  readonly version?: SemVer;
  readonly mode: "interactive" | "trigger" | "workflow" | "test";
  readonly purpose: Purpose;
  readonly delegation: Id;
  /** Trigger that has started it */
  readonly trigger?: Id;
  readonly state: SessionState;
  readonly flags: Flags;
  /** Number of its steps so far */
  readonly steps: number;
  /** The newest signed task plan; K02 shows it (getTaskPlan) */
  readonly plan?: Id;
  /** Open question to the person, in state waiting */
  readonly question?: string;
  /** Declarations at K11 that wait for an approval */
  readonly pending_actions?: ReadonlyArray<Id>;
  /** Released only after its hash is in the evidence chain */
  readonly answer?: string;
  readonly signals?: Signals;
  readonly started: Timestamp;
  readonly ended?: Timestamp;
  readonly end_reason?: EndReason;
}

export type SessionState = "starting" | "running" | "waiting" | "blocked" | "ended";

export type Severity = "low" | "medium" | "high" | "critical";

export interface Signal {
  readonly id: Id;
  readonly source: Source;
  readonly kind: Kind;
  readonly time: Timestamp;
  readonly agent?: K21IncidentsAgent;
  readonly tool?: Name;
  readonly action_type?: Name;
  readonly reference?: K21IncidentsReference;
  /** Run in which it happened; leads to the traces and the entries of the evidence chain */
  readonly run?: Id;
  /** Reason or rules that the source named, e.g. the rules of the rulebook */
  readonly codes?: ReadonlyArray<string>;
  /** What the person wrote who reported it. For people only; K08 does not get it. */
  readonly description?: string;
  readonly evidence: ReadonlyArray<EvidenceRef>;
}

/**
 * Front sessions only (ADR-0027, ADR-0029): structured signals for K01, never shown to the external
 * party
 */
export interface Signals {
  /** The question needs level E1; K01 offers the verification step of its channel */
  readonly verification_needed?: boolean;
  /**
   * The agent asks K01 to hand the conversation to a person; K01 sends the hand-over hook to K07
   * (K01 LLD part 2, 4 step 6). Not an action
   */
  readonly handover?: {
    readonly reason: "not-allowed" | "complaint" | "caller-request" | "unclear" | "other";
    /** Summary for the person; passed on marked as untrusted */
    readonly note?: string;
  };
}

/** JWS per RFC 7515, compact or detached (empty payload). */
export type Signature = string;

/**
 * Dual signature for everything verified longer than a year (coding guideline 7.3, K18 LLD 4.11):
 * JWS JSON general serialization (RFC 7515, 7.2.1) with exactly one classical signature (ES256 or
 * EdDSA) and one ML-DSA-65 signature (RFC 9964) over the same payload. The payload may be omitted
 * (detached). Verifiers require both signatures.
 */
export interface SignatureSet {
  readonly payload?: string;
  readonly signatures: ReadonlyArray<{
    /** Header with alg and kid */
    readonly protected: string;
    readonly signature: string;
  }>;
}

/** Component that noticed it; k21 for what K21 noticed itself or a person reported */
export type Source = string;

/**
 * Short name of a knowledge space, unique in its area. A token can be narrowed to it with the scope
 * read:space/<id>.
 */
export type SpaceId = string;

/** Only knowledge of these knowledge spaces (K09); they must be within the token's scope */
export type Spaces = ReadonlyArray<SpaceId>;

export interface StandingOrder {
  readonly id: Id;
  readonly signer: K02IdentityPseudonym;
  readonly content: StandingOrderContent;
  readonly content_hash: Hash;
  /**
   * Passkey signature (classical) and ML-DSA-65 signature from K18 ring k02.order/<pseudonym>;
   * valid only with both
   */
  readonly signatures: SignatureSet;
  readonly state: "active" | "expired" | "revoked" | "ended";
  readonly ended_reason?: "signer" | "key_revoked" | "deprovisioned" | "suspended" | "erasure" | "delegation_ended" | "agent_withdrawn" | "kill_switch" | "review_missed";
  readonly last_fired?: Timestamp;
  readonly evidence: EvidenceRef;
}

/**
 * What the person signs. Its RFC 8785 canonical form is the signed payload. Exactly one of schedule
 * (recurring task), event (task that an event of the platform starts) or inbound (requests from
 * other agents, ADR-0022).
 */
export interface StandingOrderContent {
  readonly agent: K02IdentityPseudonym;
  readonly delegation: Id;
  /** The task in the person's words */
  readonly task: string;
  readonly scopes: ReadonlyArray<K02IdentityScope>;
  /**
   * Only resources the signer owns (own mailbox, own files, own calendar) or sources whose rights
   * K09 holds
   */
  readonly resources: ReadonlyArray<string>;
  readonly schedule?: Schedule;
  readonly event?: EventRule;
  readonly inbound?: InboundRule;
  /** At most 90 days after signing */
  readonly expires: Timestamp;
  readonly delivery: "web" | "teams" | "mail" | "slack";
}

export interface StandingOrderNew {
  readonly content: StandingOrderContent;
  /**
   * WebAuthn assertion whose challenge is the SHA-256 of the canonical content; K02 then has K18
   * add the ML-DSA-65 signature with the person's order key
   */
  readonly passkey_assertion: {
    readonly credential_id: string;
    readonly authenticator_data: string;
    readonly client_data_json: string;
    readonly signature: string;
  };
}

export type StatementOrigin = "generated" | "human";

/**
 * In force are proposal, proven, reviewed and authoritative, each worth more than the one before.
 * invalid: one of its sources was deleted, or another statement has replaced it; rejected: a second
 * person has refused it.
 */
export type StatementStatus = "proposal" | "proven" | "reviewed" | "authoritative" | "invalid" | "rejected";

export interface StepState {
  readonly number: number;
  readonly state: StepStatus;
  readonly attempts: number;
  readonly last?: EvidenceRef;
}

/**
 * token_issued means that the crossing can take the step; what came of it is in its entry t.step
 */
export type StepStatus = "pending" | "token_issued" | "done" | "failed" | "unresolved" | "blocked" | "unknown";

/**
 * Name under which the platform uses what is registered: for an agent the ID of its entry, which
 * K02 keeps as admission_ref; for a model the ID in the catalogue of K10; for a tool the ID in K11;
 * for a knowledge space the ID in K09; for a workflow the name of its definition; for a skill its
 * name; for an app the name of the system.
 */
export type Subject = string;

export interface TakenConsequence {
  readonly id: Id;
  readonly consequence: Consequence;
  readonly state: ConsequenceState;
  /** The rule it comes from; missing if a person asked for it */
  readonly rule?: RuleVersion;
  readonly scope?: HaltScope;
  readonly target?: Name;
  /**
   * revalidate: entry of the agent in the registry (K04), where the responsible person lets it run
   * again. It is missing until K04 has been asked.
   */
  readonly entry?: Id;
  /** The halt at K14, where people release it; closing the incident does not */
  readonly halt?: Id;
  /** Error code with which it failed the last time */
  readonly code?: string;
  readonly attempts?: number;
  readonly created: Timestamp;
  readonly changed?: Timestamp;
}

/**
 * What exactly is halted: the area, the pseudonym of the agent, the tool, the action type, the run
 * of the task, the jti of the token, or the key with its version. Installation and system have
 * none. With its scope it is the name of a resource of K03, which bounds its length.
 */
export type Target = string;

/**
 * Only after an order with a target: whether what it halts is there. The halt is in force in any
 * case. found: K02 knows the agent, K04 a tool with this subject, or it is the area of the person.
 * not_found: they know none that this person may see, so the halt perhaps stops nothing.
 * not_checked: nobody answers for this scope, or not at the moment.
 */
export type TargetCheck = "found" | "not_found" | "not_checked";

export type TaskPlan = TaskPlanNew & ({
  readonly id: Id;
  readonly principal: K02IdentityPseudonym;
  readonly agent: K02IdentityPseudonym;
  readonly delegation: Id;
  readonly mandate: Mandate;
  /** SHA-256 of the canonical plan (RFC 8785), which is what the signature is over */
  readonly plan_hash: Hash;
  /** failed means a step failed twice; the plan is closed and the agent reports to the person */
  readonly state: "signed" | "closed" | "failed" | "expired";
  /** JWS over the RFC 8785 canonical plan, ML-DSA-65, K18 purpose k02.task-plan */
  readonly signature: Signature;
  readonly step_states: ReadonlyArray<StepState>;
  readonly evidence: EvidenceRef;
});

/**
 * Filed by the agent runtime for its open task grant. Principal, agent, delegation and mandate come
 * from the grant.
 */
export interface TaskPlanNew {
  readonly task_grant: Id;
  /** That of the grant (K03 purpose catalogue) */
  readonly purpose: string;
  /** What the task does, shown to the person */
  readonly summary?: string;
  /** Not after the grant's expiry */
  readonly deadline: Timestamp;
  /** Numbered from 1 on without a gap */
  readonly steps: ReadonlyArray<PlanStep>;
}

/** What the person wants the platform to remember, in their own words */
export type Text = string;

/** RFC 3339 in UTC with milliseconds. */
export type Timestamp = string;

/**
 * ID of a tool, in the form that K11, K20 and K04 use: the subject of its entry in K04, e.g. erp-
 * payments. A halt names a tool without its version and covers all of them. The ID of the entry is
 * refused: a halt with it in place of the ID of the tool would stop nothing.
 */
export type Tool = string;

/**
 * Derived from who can write, never from where something is stored (ADR-0037). External content
 * counts as untrusted input in agent sessions (K06, I-07).
 */
export type Trust = "internal" | "external";
