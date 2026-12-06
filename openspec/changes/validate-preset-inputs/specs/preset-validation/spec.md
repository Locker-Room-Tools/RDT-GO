## ADDED Requirements

### Requirement: Inclusive integer constraints

A v1 manifest SHALL support optional inclusive integer bounds named `min` and `max`. The loader SHALL reject non-integer bounds, bounds on other parameter types, and reversed limits. It SHALL validate declared defaults and effective values before planning project writes.

#### Scenario: Reject an invalid published port

- **WHEN** an operator supplies a port outside the limits declared by a preset
- **THEN** RDT identifies the parameter and its allowed limits before creating Compose or any artifact

#### Scenario: Preserve unbounded parameters

- **WHEN** a manifest leaves both bounds unset
- **THEN** the parameter keeps its existing validation and default behavior

### Requirement: Safe template diagnostics

A template failure SHALL identify its source filename or manifest field and, when available, the failing line. Its diagnostic SHALL exclude raw template expressions and parameter values.

#### Scenario: Fail after rendering part of a secret-bearing template

- **WHEN** a template renders a secret and a later expression fails
- **THEN** RDT identifies the template and its failing line without publishing the partial output, the secret, or the failing expression
