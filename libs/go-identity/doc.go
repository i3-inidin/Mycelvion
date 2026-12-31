// Package identity gives a component its proof of who it is and checks the proof of its peers
// (interface catalogue 3, K22 LLD): a certificate from K22 with one URI name
// spiffe://<installation>/<component>, valid for 24 hours, and TLS 1.3 with X25519MLKEM768 and
// ML-DSA-65 only. There is no classical alternative (ADR-0018).
//
// Trust comes from one signed bundle, verified with the bundle key that was installed out of band,
// and from revocation lists. Package localca is the certificate authority for tests and for the
// development stand-in of K22.
package identity
