## Decisions

1. Read one UTF-8 JSON object with a 64 KiB input limit. Reject duplicates, extra JSON, and values other than strings, booleans and signed 64-bit integers.
2. Keep decoding in the CLI and parameter validation in the preset core. Preserve the existing conversion of text flags and validate native values using the same schema.
3. Reject simultaneous stdin and flag input before reading stdin. Omit rejected raw keys and values from stdin diagnostics. Apply existing secret redaction to previews and preserve explicit template output when applying.
