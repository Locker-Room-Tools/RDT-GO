## Decisions

1. Reuse override path checks, file snapshots, dry-run and the transaction used by add.
2. Require the named service to be present in the base. Generate an explicit image field or `ports: !reset []` using YAML nodes.
3. Insert only missing fields in an existing override. Report a conflict when the override already defines a requested field, including through a YAML merge. Additions into shared or inherited mappings can affect other services and are refused.
4. Compose performs the final merge. Changing the image in an override does not migrate volumes or application data.
