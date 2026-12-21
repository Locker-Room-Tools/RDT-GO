import { getCollection } from 'astro:content';

export const matches: [string, string][] = [
  ['rdt add', 'docs/compose/#add-a-service'],
  ['rdt wizard', 'docs/compose/#add-a-preset-interactively'],
  ['rdt compose override', 'docs/compose/#override-an-existing-service'],
  ['rdt compose image-updates', 'docs/compose/#preview-image-tag-updates'],
  ['rdt compose image-digests', 'docs/compose/#pin-or-refresh-an-image-digest'],
  ['rdt history', 'docs/history/'],
  ['rdt undo', 'docs/history/#undo-the-latest-addition'],
  ['rdt doctor', 'docs/history/#diagnose-the-project'],
  ['rdt preset list', 'docs/presets/'],
  ['rdt preset show', 'docs/presets/'],
  ['rdt bundle', 'docs/bundles/'],
  ['rdt bundle verify', 'docs/bundles/#verify-a-portable-project'],
  ['rdt bundle plan', 'docs/bundles/#plan-a-managed-bundle'],
  ['rdt bundle apply', 'docs/bundles/#apply-and-update-a-managed-bundle'],
  ['rdt bundle export', 'docs/bundles/#export-a-supported-compose-file'],
  ['rdt bundle validate', 'docs/bundles/#validate-a-bundle-in-ci'],
  ['rdt-mcp', 'docs/integrations/#use-the-mcp-adapter'],
  ['rdt compose diagnose', 'docs/integrations/#cli-api-for-scripts'],
  ['rdt compose env', 'docs/integrations/#cli-api-for-scripts'],
  ['rdt preset validate', 'docs/integrations/#cli-api-for-scripts'],
];

for (const page of await getCollection('docs')) {
  if (page.data.draft || !page.data.pagefind) continue;
  matches.push([page.data.title.toLowerCase(), page.id + '/']);
  if (page.id === 'docs/presets') {
    // Use the embedded catalog table, excluding later configuration examples.
    const intro = page.body?.split(/^## /m)[0] ?? '';
    for (const row of intro.match(/^\|.*\|$/gm) ?? []) {
      for (const [, preset] of row.matchAll(/`([a-z0-9-]+)`/g)) matches.push([preset, page.id + '/']);
    }
  }
}
