## Decisions

1. Pass local Compose files in their requested order to `docker compose config --quiet`. Delegate environment lookup and interpolation to Compose.
2. Parse unset-variable warnings even on successful Compose exits. Also recognize required-variable errors in Compose files and dotenv files. Expose variable names and stable error codes. Discard resolved values and raw diagnostic text.
3. Keep the existing JSON envelope and process exit conventions. Failed checks include `valid: false`; incorrect usage uses the existing argument error.
