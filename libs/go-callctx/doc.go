// Package callctx carries the mandatory context of every call between components (I-01, interface
// catalogue 3): purpose, run, trace and deadline as headers, and the access token of K02 with its
// proof of possession when a person or an agent is behind the call.
//
// A token is verified offline (K02 LLD 4.3). What cannot be verified is refused; a call without its
// context is never completed with guessed values.
package callctx
