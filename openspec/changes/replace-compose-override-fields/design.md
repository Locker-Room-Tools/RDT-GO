## Decisions

1. Reuse base and output validation and the snapshot-checked write transaction. Treat replacement as opt-in on each command invocation.
2. Resolve requested names through YAML merges and require each existing field to belong directly to the selected override service. Reject alias values and shared anchor definitions that would affect another part of the document.
3. Edit byte spans bounded by the selected fields, insert missing fields through the existing planner, and check the resulting YAML tree against the planned changes.
4. Redact old source text and nearby text on affected lines in both text and JSON previews. Show the generated image and port reset.
