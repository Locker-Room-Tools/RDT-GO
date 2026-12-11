# 0006. Defer terminal localization

**Decision for v1.5.0** · [Issue #76](https://github.com/Locker-Room-Tools/RDT-GO/issues/76)

[Issue #45](https://github.com/Locker-Room-Tools/RDT-GO/issues/45) requested English and Russian CLI and TUI parity with Python. The request and the discussion on #76 supplied no specific blocked workflow, additional language request or committed reviewer. This leaves actual demand open.

Keep English for this release. Ask reporters for the language, command or screen, exact confusing text and task they could not complete. If onboarding is the barrier, start with a short Russian walkthrough covering preset selection, preview, confirmation and recovery. Require a fluent reviewer to update it alongside workflow changes. If reports identify terminal messages as the barrier, scope a separate issue for the affected screens with English fallback, tests for both languages and a named translation maintainer. Keep command names, flags, error codes, and machine output stable.
