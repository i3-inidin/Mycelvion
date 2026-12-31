# Deployment

The package with which an installation is set up, updated and operated (K18, [low-level design](../docs/components/K18-keys-package-operations/lld-operations.md), section 5). An installation is one package per customer ([ADR-0002](../docs/decisions/ADR-0002.md)).

The directory is empty until the first units exist. Descriptions of the units (image, ports, allowed connections, stores, secrets) come before anything that is specific to one runtime.
