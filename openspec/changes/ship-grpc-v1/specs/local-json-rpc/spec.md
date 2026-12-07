## REMOVED Requirements

### Requirement: Versioned RPC over local HTTP

**Reason**: The supported Go-to-.NET integration uses generated gRPC bindings.

**Migration**: Generate a client from `api/rdt/v1/rdt.proto` and launch `rdt-grpc` for the project. Local scripts can continue using `rdt --json`.
