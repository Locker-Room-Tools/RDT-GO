using Grpc.Core;
using Grpc.Net.Client;
using Rdt.Grpc.V1;

if (args.Length != 1)
{
    Console.Error.WriteLine("Usage: Client <loopback endpoint>");
    return 2;
}

using var channel = GrpcChannel.ForAddress(args[0]);
var client = new RdtPreview.RdtPreviewClient(channel);
const long exactLimit = 9_007_199_254_740_993L;
const string syntheticSecret = "synthetic-pilot-private-token";

var description = await client.DescribePresetAsync(new DescribePresetRequest { PresetId = "typed-demo" },
    deadline: DateTime.UtcNow.AddSeconds(5));
var fields = description.Parameters.ToDictionary(field => field.Name);
Check(fields["label"].Kind == ParameterKind.String && fields["label"].DefaultValue.StringValue == "gateway",
    "Expected a string field and its default.");
Check(fields["enabled"].Kind == ParameterKind.Boolean && fields["enabled"].DefaultValue.BoolValue,
    "Expected a boolean field and its default.");
Check(fields["shard_limit"].Kind == ParameterKind.Integer && fields["shard_limit"].Required &&
      fields["shard_limit"].HasMin && fields["shard_limit"].HasMax &&
      fields["shard_limit"].Min == exactLimit && fields["shard_limit"].Max == exactLimit,
    "Expected exact signed 64-bit bounds from the manifest.");
Check(fields["token"].Secret && fields["token"].DefaultValue is null, "Expected secret metadata only.");
foreach (var field in description.Parameters)
{
    Console.WriteLine($"{field.Name} ({field.Kind})");
}

var request = new PreviewAddRequest
{
    PresetId = description.PresetId,
    BaseFile = "compose.yaml",
    ComposeFile = "compose.dev.yaml",
    Parameters =
    {
        ["label"] = new ParameterValue { StringValue = "from-dotnet" },
        ["enabled"] = new ParameterValue { BoolValue = false },
        ["shard_limit"] = new ParameterValue { Int64Value = exactLimit }
    }
};

var preview = await client.PreviewAddAsync(request, deadline: DateTime.UtcNow.AddSeconds(5));
Check(preview.Files is [{ Path: "compose.dev.yaml", Action: FileAction.Create }],
    "Expected a plan to create one Compose override.");
Check(preview.Diff.Contains("LABEL: \"from-dotnet\"", StringComparison.Ordinal) &&
      preview.Diff.Contains("ENABLED: \"false\"", StringComparison.Ordinal) &&
      preview.Diff.Contains($"SHARD_LIMIT: \"{exactLimit}\"", StringComparison.Ordinal),
    "Expected all three oneof values in the preview.");
Console.Write(preview.Diff);

request.Parameters["token"] = new ParameterValue { StringValue = syntheticSecret };
preview = await client.PreviewAddAsync(request, deadline: DateTime.UtcNow.AddSeconds(5));
Check(preview.Diff.Contains("[redacted]", StringComparison.Ordinal) &&
      !preview.Diff.Contains(syntheticSecret, StringComparison.Ordinal), "Expected a redacted secret preview.");

request.Parameters["shard_limit"] = new ParameterValue { StringValue = syntheticSecret };
await CheckInvalidArgument(client, request, "must be an integer");
request.Parameters["shard_limit"] = new ParameterValue { Int64Value = exactLimit - 1 };
await CheckInvalidArgument(client, request, "between");
request.Parameters["shard_limit"] = new ParameterValue();
await CheckInvalidArgument(client, request, "has no");
var bundlePreview = await client.PreviewBundleAsync(new PreviewBundleRequest
{
    BaseFile = "compose.yaml",
    ComposeFile = "compose.dev.yaml",
    Bundle = $$"""
        format_version: 1
        presets:
          - id: typed-demo
            params:
              label: from-dotnet
              enabled: false
              shard_limit: {{exactLimit}}
              token: {{syntheticSecret}}
        """
}, deadline: DateTime.UtcNow.AddSeconds(5));
Check(bundlePreview.Files is [{ Path: "compose.dev.yaml", Action: FileAction.Create }] &&
      bundlePreview.Diff.Contains("[redacted]", StringComparison.Ordinal) &&
      !bundlePreview.Diff.Contains(syntheticSecret, StringComparison.Ordinal), "Expected a redacted bundle preview.");

Console.WriteLine("Typed preview, bundle preview, manifest validation, and secret redaction passed.");
return 0;

static void Check(bool condition, string message)
{
    if (!condition)
        throw new InvalidOperationException(message);
}

static async Task CheckInvalidArgument(RdtPreview.RdtPreviewClient client, PreviewAddRequest request, string expected)
{
    try
    {
        await client.PreviewAddAsync(request, deadline: DateTime.UtcNow.AddSeconds(5));
    }
    catch (RpcException error) when (error.StatusCode == StatusCode.InvalidArgument)
    {
        Check(error.Status.Detail.Contains(expected, StringComparison.Ordinal) &&
              !error.Status.Detail.Contains("synthetic-pilot-private-token", StringComparison.Ordinal),
            "Expected a safe validation error.");
        return;
    }
    throw new InvalidOperationException("The server accepted an invalid parameter.");
}
