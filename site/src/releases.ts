import { readFileSync } from 'node:fs';
import { micromark } from 'micromark';

export const repo = 'https://github.com/Locker-Room-Tools/RDT-GO';

// Editorial headlines for the original archive. New versions use the release notes directly.
const highlights: Record<string, { title: string; summary?: string }> = {
  'v2.14.0': { title: 'Find the right command', summary: 'Get help for a specific command, see suggestions for misspelled presets and review a summary of the files RDT wrote.' },
  'v2.13.0': { title: 'Build a linked pair of presets' },
  'v2.12.0': { title: 'Named instances in local catalogs' },
  'v2.11.0': { title: 'Find compatible presets' },
  'v2.10.1': { title: 'Bundle options in any order' },
  'v2.10.0': { title: 'Seven more presets support names' },
  'v2.9.0': { title: 'Reopen a bundle in the terminal' },
  'v2.8.0': { title: 'Connect instances in the terminal' },
  'v2.7.0': { title: 'Verify bundles in a fresh checkout' },
  'v2.6.0': { title: 'Link databases and admin tools' },
  'v2.5.0': { title: 'Generate without a history database' },
  'v2.4.0': { title: 'Plan against an existing project' },
  'v2.3.0': { title: 'Share presets across projects' },
  'v2.2.0': { title: 'Build reusable stacks' },
  'v2.1.0': { title: 'Track generated resources' },
  'v2.0.0': { title: 'A new history store for project writes' },
  'v1.5.0': { title: 'Work with existing Compose files' },
  'v1.4.0': { title: 'Decisions about the scope of RDT' },
  'v1.3.0': { title: 'Preview cleanup after service removal' },
  'v1.2.0': { title: 'Configure Filebeat inputs' },
  'v1.1.0': { title: 'Custom web server names' },
  'v1.0.0': { title: 'Declare service dependencies' },
  'v0.9.0': { title: 'Inspect Compose environment variables' },
  'v0.8.0': { title: 'Set a fixed container name' },
  'v0.7.0': { title: 'More detail in the preset catalog' },
  'v0.6.0': { title: 'Keep building after applying changes' },
  'v0.5.0': { title: 'Filter presets in the terminal' },
  'v0.4.1': { title: 'Portable update cleanup' },
  'v0.4.0': { title: 'Browse presets in the terminal' },
  'v0.3.0': { title: 'Check for portable updates' },
  'v0.2.0': { title: 'Shell and PowerShell installers' },
  'v0.1.0': { title: 'First release of RDT Go' },
};

function plain(text: string) {
  return text.replace(/\[([^\]]+)\]\([^)]+\)/g, '$1').replace(/[*\x60]/g, '').replace(/\s+/g, ' ').trim();
}

function release(tag: string, published: string, prerelease: boolean, markdown: string, name?: string, archive = false) {
  const highlight = highlights[tag];
  const heading = markdown.match(/^#{2,3} (.+)$/m)?.[1];
  const paragraph = markdown.replace(/^#{1,6} .+$/gm, '').trim()
    .split(/\r?\n\s*\r?\n|\r?\n(?=[-*] )/).find(p => !/^(?:\x60\x60\x60|<!--)/.test(p));
  const lead = plain((paragraph || '').replace(/^[-*>] /, ''));
  const summary = highlight?.summary ?? (lead.length <= 220 ? lead : lead.slice(0, 217).replace(/\s+\S*$/, '') + '…');
  const title = highlight?.title ?? plain(name || (heading && !/^(Changed|Added|Fixed|Removed|What's Changed|Upgrading from .*)$/i.test(heading) && heading) || 'RDT Go ' + tag);
  const date = published.slice(0, 10);
  const when = new Date(date).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'UTC' });
  return {
    tag, date, when, prerelease, archive, title, summary,
    breaking: /\*\*Breaking:\*\*|^#{2,3} Breaking changes/im.test(markdown),
    html: micromark(markdown.trim()),
  };
}

interface Published { tag: string; published: string; prerelease: boolean }
const published: Published[] = JSON.parse(readFileSync('.releases.json', 'utf8'));
published.sort((a, b) => b.published.localeCompare(a.published));

export const releases = published.map(({ tag, published, prerelease }) => {
  const markdown = readFileSync('../docs/releases/' + tag + '.md', 'utf8').replace(/^# .+\n/, '');
  return release(tag, published, prerelease, markdown);
});

export const changelog = import.meta.env.BASE_URL + 'changelog/';
export const pageSize = 3;
export const pagePath = (page: number, all: boolean) =>
  [all ? 'all' : '', page > 1 ? String(page) : ''].filter(Boolean).join('/');
export const pageUrl = (page: number, all: boolean) => {
  const path = pagePath(page, all);
  return path ? changelog + path + '/' : changelog;
};
export const notesUrl = (tag: string) => changelog + 'release/' + tag + '/';
export const stable = releases.filter(r => !r.prerelease && !r.archive);
export type Release = typeof releases[number];
