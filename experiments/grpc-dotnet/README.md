# Go and .NET gRPC pilot

The pilot exercises one workflow. A generated .NET client reads the parameter metadata for a local preset, then requests a Compose preview. The Go adapter calls RDT's existing manifest reader, parameter validator and dry-run planner.

The [shared contract](rdt.proto) defines both operations. Grpc.Tools generates the C# client at build time. The Go service interface and messages are generated from the same file. Preset parameter keys are dynamic, and `ParameterValue` uses `oneof` for string, boolean and signed 64-bit integer values. Defaults, required fields and bounds come from the manifest.

## Run the pilot

Use Go 1.26 or newer and a .NET 10 SDK.

```sh
sh experiments/grpc-dotnet/smoke.sh
```

The script uses a temporary project and starts an HTTP/2 gRPC listener on an available IPv4 loopback port. It stops the server and removes the fixture on exit. Extra arguments go to `dotnet build`, so a NuGet mirror can be selected using `--source`.

The client checks manifest metadata, all three value types, exact preservation of `9007199254740993`, three validation errors and secret redaction. The script compares the original Compose file byte for byte and checks that the preview created no files. The pilot ran on macOS arm64 with Go 1.27.4 and .NET 10.

## Regenerate the Go bindings

Use `protoc` 35.1 and the pinned plugins. The `Grpc.Tools` 2.86.0 package used by the client contains this compiler version on macOS.

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.12
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.2

PATH="$(go env GOPATH)/bin:$PATH" protoc -I experiments/grpc-dotnet \
  --go_out=experiments/grpc-dotnet/server --go_opt=module=rdt/experiments/grpcdotnet \
  --go-grpc_out=experiments/grpc-dotnet/server --go-grpc_opt=module=rdt/experiments/grpcdotnet \
  experiments/grpc-dotnet/rdt.proto
```

## Decision

For a long-lived Go and .NET integration, use gRPC and the shared contract. For occasional local calls, use the JSON CLI through a child process. The pilot covers the metadata-to-preview workflow. Production adoption and JSON-RPC migration are outside this experiment.
