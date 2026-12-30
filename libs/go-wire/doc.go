// Package wire holds the Go form of the common contract types in contracts/common.yaml
// (interface catalogue, section 4): identifiers, time stamps, hashes, key and evidence references,
// and the canonical JSON form over which K13 and K18 compute hashes.
//
// Every type validates its input when it is parsed or decoded from JSON, so a value of one of these
// types is well-formed. No component defines its own variant.
package wire
