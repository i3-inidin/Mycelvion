# pqc-compat-node

The Node.js side of the compatibility tests in [`tools/pqc-compat`](../pqc-compat/README.md). The tests start this program from its source; nobody else needs it.

`node src/main.ts serve|dial <directory>` accepts or opens one TLS connection with the settings of a component, as [`tools/pqc-compat-go`](../pqc-compat-go/README.md) does with Go. The directory holds the certificates and keys of one test.
