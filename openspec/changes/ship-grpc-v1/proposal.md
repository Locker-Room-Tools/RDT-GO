## Why

The long-lived .NET integration benefits from generated client and server bindings. The pilot confirmed that the shared contract can carry preset metadata and typed overrides through a Compose preview.

## What Changes

- Promote the gRPC pilot to the optional `rdt-grpc` executable.
- Provide the five read-only catalog, validation and preview operations through the same RDT core.
- Replace the JSON-RPC endpoint with the v1 Protobuf contract.
- Verify the compiled server with Go and .NET clients.

## Capabilities

### New Capabilities

- `grpc-v1`: Versioned loopback gRPC for catalog and preview operations.

### Modified Capabilities

- `local-json-rpc`: Retire the separate JSON-RPC server.

## Impact

Clients of the prototype JSON-RPC endpoint need to use generated gRPC bindings or invoke the ordinary JSON CLI. The MCP adapter remains a separate stdio executable.
