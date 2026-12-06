## Decisions

1. List preset IDs in alphabetical order. A candidate is a catalog directory with a valid ID and a regular manifest.
2. Share catalog access and strict manifest decoding with rendering. Describe the declared parameters without loading templates or evaluating Compose.
3. Display types, whether a value must be provided, declared defaults and integer bounds. Redact secret defaults and omit their bounds.
