// Package problem implements the errors of the platform: RFC 9457 problems with a stable code
// (interface catalogue, section 5), the chain back to the origin of an error, and the catalogue
// that says for every code what the caller, the person and the administrator learn (ADR-0042).
//
// A component creates problems only through its Catalogue, so it cannot return a code that is not
// in its contract. The exact cause stays inside the process for logs and evidence; only the
// catalogued texts travel.
package problem
