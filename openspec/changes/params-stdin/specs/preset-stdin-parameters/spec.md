## ADDED Requirements

### Requirement: Read one typed preset parameter object

With `--params-stdin`, `rdt add` and `rdt preset validate` SHALL accept exactly one UTF-8 JSON object up to 64 KiB. Keys SHALL be unique. Values SHALL be native strings, booleans or signed 64-bit integers. The preset manifest SHALL validate keys, types, required values and bounds. JSON strings SHALL retain their type during validation.

#### Scenario: An integer arrives as a JSON string

- **WHEN** a caller supplies `{"port":"8181"}` for an integer parameter
- **THEN** RDT reports the type mismatch without rendering or writing files

#### Scenario: A second document follows the object

- **WHEN** a caller sends a second JSON value after the object
- **THEN** RDT rejects the input before writing project files

### Requirement: Select one parameter source

RDT SHALL reject using `--params-stdin` and `--set` together before reading stdin.

#### Scenario: A caller supplies both sources

- **WHEN** a caller passes both parameter flags
- **THEN** RDT reports an argument error

### Requirement: Protect supplied secret values in CLI output

RDT SHALL omit rejected raw stdin keys and values from diagnostics and apply its existing secret redaction to dry-run results. An explicit apply SHALL render the requested outputs according to the preset.

#### Scenario: A preview receives a secret parameter

- **WHEN** a local preset declares a secret and a caller supplies it over stdin with dry-run enabled
- **THEN** the preview withholds the secret and project files remain unchanged
