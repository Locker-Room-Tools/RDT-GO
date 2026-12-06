## Decisions

1. Edit the byte span of the explicit service entry. Reparse and compare the resulting YAML tree to the expected deletion before writing.
2. Use the existing transaction for the selected file and guard against concurrent changes to the optional base. Redact modified original text in the preview.
3. Derive presence and direct `depends_on` references from the supplied model. The reported scope identifies the selected Compose file or override.
