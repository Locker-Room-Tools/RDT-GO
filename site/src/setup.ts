import guide from '../../docs/index.md?raw';
import integrations from '../../docs/guide/integrations.md?raw';

const shell = guide.match(/^curl .+$/m)?.[0];
const windows = guide.match(/^& .+$/m)?.[0];
const config = integrations.match(/```json\s*(\{\s*"mcpServers"[\s\S]*?)\s*```/)?.[1];
if (!shell || !windows || !config) throw new Error('Missing installer or MCP example in the guides');

const presets = [['Redis', '6380'], ['Postgres', '5433']].map(([name, port]) => {
  const args = name.toLowerCase() + ' --set port=' + port;
  return { name, port, preview: 'rdt add ' + args + ' --dry-run', validation: 'rdt --json preset validate ' + args };
});
export const groups = {
  install: {
    label: 'Platform',
    options: [
      { id: 'unix', name: 'macOS / Linux', file: 'Terminal', code: shell,
        hint: 'Review the script first. The default destination is ~/.local/bin.',
        check: 'Run rdt --version. If needed, add the printed directory to PATH and reopen your shell.' },
      { id: 'windows', name: 'Windows', file: 'PowerShell', code: windows,
        hint: 'Review the script first. The default destination is %LOCALAPPDATA%\\RDT\\bin.',
        check: 'Reopen PowerShell and run rdt --version. Add the printed directory to your user Path if needed.' },
    ],
  },
  service: {
    label: 'Service preset',
    options: presets.map(({ name, port, preview, validation }) => ({
      id: name.toLowerCase(), name, file: 'Terminal', code: preview, validation,
      hint: 'Inspect the proposed service and host port ' + port + '. A dry run leaves compose.yaml unchanged.',
      check: 'Run rdt preset show ' + name.toLowerCase() + ' to check the available parameters before applying changes.',
    })),
  },
  integration: {
    label: 'Integration',
    options: [
      { id: 'mcp', name: 'MCP client', file: 'Client settings · JSON', code: config,
        hint: 'Merge the server entry into your settings and replace both paths. On Windows use rdt-mcp.exe and forward slashes.',
        check: 'Restart your client and ask it to call preset_show for the selected preset. Expect the preset parameters.' },
      { id: 'cli', name: 'JSON API', file: 'Terminal', code: presets[0].validation,
        hint: 'Use structured output to validate a preset in a script without writing a Compose file.',
        check: 'Expect ok and result.valid to be true. Check the exit code before continuing.' },
    ],
  },
};
