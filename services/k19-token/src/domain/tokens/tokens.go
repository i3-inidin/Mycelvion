// Package tokens makes the content of an action token (K19 LLD 1): who acts for whom comes from the access
// token, what may be done from the decision of K11.
package tokens

import (
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/i3-inidin/Mycelvion/libs/go-callctx"
	"github.com/i3-inidin/Mycelvion/libs/go-contract"
	"github.com/i3-inidin/Mycelvion/libs/go-wire"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/decisions"
	"github.com/i3-inidin/Mycelvion/services/k19-token/src/domain/revocations"
)

//go:embed generated/k19.action-token-claims.v1.json
var formText []byte

// form is the contract of the claims.
var form = contract.MustLoad(formText)

const (
	// Purpose is the purpose of K18 under which K19 signs.
	Purpose = "k19.action-token"
	// Kind is the type of a token in its header.
	Kind = "mycelvion-action+jwt"
	// longest is the longest life of a token (ADR-0020), in seconds.
	longest = 180
	// shortest is what an action needs at least, in seconds.
	shortest = 10
	// write is the mode of every action that is not a read.
	write = "write"
)

// ErrTooLate means that something the action depends on ends too soon.
var ErrTooLate = errors.New("too little time is left for the action")

// Claims are the content of a token (contract k19.action-token-claims.v1).
type Claims struct {
	Issuer       string               `json:"iss"`
	ID           wire.ID              `json:"jti"`
	Subject      wire.Pseudonym       `json:"sub"`
	Actor        *callctx.Actor       `json:"act,omitzero"`
	Confirmation callctx.Confirmation `json:"cnf"`
	Area         wire.Area            `json:"area"`
	Purpose      string               `json:"purpose"`
	Delegation   wire.ID              `json:"del,omitzero"`
	Step         callctx.Step         `json:"stp"`
	RetryOf      *wire.EvidenceRef    `json:"retry_of,omitzero"`
	Action       string               `json:"action"`
	Tool         string               `json:"tool"`
	Target       string               `json:"target"`
	Mode         string               `json:"mode"`
	Parameters   wire.Hash            `json:"params"`
	Decisions    Decisions            `json:"decisions"`
	Versions     Versions             `json:"versions"`
	Epoch        int64                `json:"epoch"`
	IssuedAt     int64                `json:"iat"`
	Expires      int64                `json:"exp"`
}

// Decisions are the decisions a token rests on.
type Decisions struct {
	Access      wire.ID  `json:"k03"`
	Reservation wire.ID  `json:"k16"`
	Gateway     wire.ID  `json:"k11"`
	Approval    *wire.ID `json:"approval"`
}

// Versions are the versions of the rules that were applied.
type Versions struct {
	Policy   string `json:"policy"`
	Rulebook string `json:"rulebook"`
}

// Grounds is everything a token is made from.
type Grounds struct {
	Issuer string
	Epoch  int64
	// Token is the access token of the call; it names a plan step.
	Token    *callctx.Token
	Decision decisions.Decision
	// Runtime is the thumbprint of the key of the agent's runtime.
	Runtime string
	// RetryOf is the entry of the first attempt, for the second one.
	RetryOf *wire.EvidenceRef
	// Reserved is when the reservation of K16 ends.
	Reserved time.Time
}

// New returns the content of a token that is issued now. It ends with whatever the action depends on
// that ends first.
func New(from Grounds, now time.Time) (Claims, error) {
	issued := now.Unix()
	expires := min(issued+min(from.Decision.Lifetime, longest), from.Token.Expires, from.Reserved.Unix())
	claims := Claims{
		Issuer: from.Issuer, ID: wire.NewID(), Epoch: from.Epoch, IssuedAt: issued, Expires: expires,
		Subject: from.Token.Subject, Actor: from.Token.Actor, Area: from.Token.Area,
		Delegation: from.Token.Delegation, Step: *from.Token.Step, RetryOf: from.RetryOf,
		Confirmation: callctx.Confirmation{Thumbprint: from.Runtime},
		Purpose:      from.Decision.Purpose, Action: from.Decision.Action, Tool: from.Decision.Tool,
		Target: from.Decision.Target, Mode: write, Parameters: from.Decision.Parameters,
		Decisions: Decisions{
			Access: from.Decision.Access, Reservation: from.Decision.Reservation, Gateway: from.Decision.ID,
		},
		Versions: Versions{Policy: from.Decision.Policy, Rulebook: from.Decision.Rulebook},
	}
	if from.Decision.Approval != "" {
		claims.Decisions.Approval = &from.Decision.Approval
	}
	return claims, claims.CheckTime(now)
}

// CheckTime returns ErrTooLate when too little time is left for the action.
func (c Claims) CheckTime(now time.Time) error {
	if left := c.Expires - now.Unix(); left < shortest {
		return fmt.Errorf("%w: %d seconds", ErrTooLate, left)
	}
	return nil
}

// Payload returns the claims as they are signed, if they match their contract.
func (c Claims) Payload() ([]byte, error) {
	payload, err := json.Marshal(c, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("claims of an action token: %w", err)
	}
	if err := form.CheckDocument(payload); err != nil {
		return nil, fmt.Errorf("claims of an action token: %w", err)
	}
	return payload, nil
}

// End is when the token expires.
func (c Claims) End() time.Time { return time.Unix(c.Expires, 0) }

// Reaches returns everything by which the token can be revoked, besides its signing key. The run is not
// in the token, so it comes from the call; so does who gave the agent its task. A halt names a tool
// without its version and covers all of them (K14 LLD 2).
func (c Claims) Reaches(run wire.ID, instructor wire.Pseudonym) []revocations.Reach {
	tool, _, _ := strings.Cut(c.Tool, "@")
	list := []revocations.Reach{
		{Scope: revocations.Installation},
		{Scope: revocations.Token, Target: string(c.ID)},
		{Scope: revocations.Area, Target: string(c.Area)},
		{Scope: revocations.Principal, Target: string(c.Subject)},
		{Scope: revocations.Principal, Target: string(instructor)},
		{Scope: revocations.Delegation, Target: string(c.Delegation)},
		{Scope: revocations.Plan, Target: string(c.Step.Plan)},
		{Scope: revocations.Task, Target: string(run)},
		{Scope: revocations.ActionType, Target: c.Action},
		{Scope: revocations.Tool, Target: tool},
	}
	for actor := c.Actor; actor != nil; actor = actor.Actor {
		scope := revocations.Principal
		if actor.Subject.IsAgent() {
			scope = revocations.Agent
		}
		list = append(list,
			revocations.Reach{Scope: scope, Target: string(actor.Subject)},
			revocations.Reach{Scope: revocations.Runtime, Target: string(actor.Runtime)})
	}
	return slices.DeleteFunc(list, func(each revocations.Reach) bool {
		return each.Target == "" && each.Scope != revocations.Installation
	})
}
