## ADDED Requirements

### Requirement: Manifest-driven prompts

The wizard SHALL prompt for parameters using the chosen preset manifest and validate answers using the same rules as non-interactive add. It SHALL hide secret input at a terminal and omit secret values from diagnostics and previews.

#### Scenario: Configure a local preset

- **WHEN** a user runs the wizard with a local preset directory
- **THEN** it prompts for fields from that preset and shows their types and applicable defaults
- **AND** an invalid answer can be corrected before any project files are written

### Requirement: Approval before writing a project

The wizard SHALL show a diff before writing project files. It SHALL require an explicit affirmative answer and use the shared project's write transaction.

#### Scenario: Decline the preview

- **WHEN** a user declines the plan or ends input before confirming
- **THEN** the project is left untouched

#### Scenario: Project changes during confirmation

- **WHEN** a Compose input changes after the preview
- **AND** the user approves the plan
- **THEN** the wizard reports that the plan is stale and preserves the user's edits
