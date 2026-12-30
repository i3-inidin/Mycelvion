# pqc-compat-go

The Go side of the compatibility tests in [`tools/pqc-compat`](../pqc-compat/README.md). The tests build this program and start it; nobody else needs it.

`pqc-compat-go serve|dial <directory>` accepts or opens one TLS connection with the settings of a component. `pqc-compat-go sign|verify <directory>` signs or verifies with ML-DSA-65 over an external μ. The directory holds the certificates, keys and messages of one test.
