import assert from 'node:assert/strict';
import { existsSync, readFileSync, readdirSync } from 'node:fs';
import test from 'node:test';

const origin = process.env.SITE_ORIGIN || 'https://locker-room-tools.github.io';
const base = (process.env.SITE_BASE || '/RDT-GO/').replace(/\/$/, '') + '/';
const html = file => readFileSync('dist/' + file, 'utf8');

test('the overview leads to Quick start and the documentation is searchable', () => {
  assert.ok(html('index.html').includes('href="' + base + 'docs/"'));
  assert.ok(html('index.html').includes('rel="canonical" href="' + new URL(base, origin).href + '"'));
  assert.ok(html('docs/index.html').includes('href="https://lockertools.org/"'));
  assert.match(html('docs/index.html'), /<h1[^>]*>Quick start<\/h1>/);
  assert.ok(existsSync('dist/pagefind/pagefind.js'));
});

test('local pages, fragments and assets resolve inside the deployment base', () => {
  for (const file of readdirSync('dist', { recursive: true }).filter(f => f.endsWith('.html'))) {
    const page = new URL(base + file, origin);
    for (const [, ref] of html(file).matchAll(/\b(?:href|src)="([^"]+)"/g)) {
      const url = new URL(ref, page);
      if (url.origin !== page.origin) continue;
      assert.ok(url.pathname.startsWith(base), file + ' escapes the base with ' + ref);
      // Starlight canonicalizes the Pages error document to /404/.
      if (file === '404.html' && ref === new URL(base + '404/', origin).href) continue;
      const target = url.pathname.slice(base.length).replace(/\/$/, '/index.html') || 'index.html';
      assert.ok(existsSync('dist/' + target), file + ' links to missing ' + ref);
      if (url.hash) {
        const id = decodeURIComponent(url.hash.slice(1));
        assert.ok(html(target).includes('id="' + id + '"'), file + ' links to missing ' + ref);
      }
    }
  }
});

test('all guides retain a single title and their old entry points', () => {
  for (const file of readdirSync('../docs/guide').filter(name => name.endsWith('.md'))) {
    const slug = file.slice(0, -3);
    const page = html('docs/' + slug + '/index.html');
    assert.equal(page.match(/<h1\b/g)?.length, 1, file);
    const legacy = html('guide/' + slug + '.html');
    assert.ok(legacy.includes('href="' + base + 'docs/' + slug + '/"'), file);
    assert.ok(legacy.includes('location.hash'), file);
  }
  assert.ok(html('docs/index.html').includes('id="get-started"'));
  for (const schema of ['preset', 'stack']) {
    const file = 'schemas/' + schema + '.schema.json';
    assert.equal(html(file), readFileSync('../docs/' + file, 'utf8'));
  }
});

test('both Cargo Port scenes and the three dry runs ship with the landing page', () => {
  const overview = html('index.html');
  for (const theme of ['light', 'dark']) assert.ok(overview.includes(base + 'cargo-port-' + theme + '.png'));
  for (const preset of ['redis', 'postgres', 'nginx-static']) {
    assert.ok(overview.includes('rdt add ' + preset + ' --dry-run'));
  }
});
