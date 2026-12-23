import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';
import { satteri } from '@astrojs/markdown-satteri';

const base = (process.env.SITE_BASE || '/').replace(/\/$/, '') + '/';
const repo = 'https://github.com/Locker-Room-Tools/RDT-GO';

// Keep repository-relative links usable both on GitHub and on Pages.
const guideLinks = {
  name: 'rdt-guides',
  heading(node, ctx) {
    if (node.depth !== 1) return;
    // Starlight supplies the title. Keep the old GitHub Pages fragment.
    const id = ctx.textContent(node).toLowerCase().replace(/[^a-z0-9]+/g, '-');
    return { type: 'html', value: '<span id="' + id + '"></span>' };
  },
  link(node, ctx) {
    const match = node.url.match(/^(?:guide\/|\.\.\/)?([\w-]+)\.md(#.*)?$/);
    if (match) {
      const path = match[1] === 'index' ? '' : match[1] + '/';
      ctx.setField(node, 'url', base + 'docs/' + path + (match[2] || ''));
    } else if (node.url.startsWith('../schemas/')) {
      ctx.setField(node, 'url', base + node.url.slice(3));
    } else if (node.url.startsWith('../')) {
      ctx.setField(node, 'url', new URL(node.url, repo + '/blob/main/docs/guide/').href);
    }
  },
};

export default defineConfig({
  site: process.env.SITE_ORIGIN || 'https://rdt.lockertools.org',
  base,
  trailingSlash: 'always',
  devToolbar: { enabled: false },
  markdown: { processor: satteri({ mdastPlugins: [guideLinks] }) },
  integrations: [
    starlight({
      title: 'RDT Go',
      markdown: { processedDirs: ['../docs'] },
      description: 'Learn how to build, preview and validate Docker Compose projects with RDT Go.',
      favicon: '/assets/rdt-logo.svg',
      social: [{ icon: 'github', label: 'GitHub', href: repo }],
      customCss: ['./src/theme.css', './src/docs.css'],
      pagefind: {
        ranking: { metaWeights: { title: 12 }, termSimilarity: 15 },
      },
      components: {
        Header: './src/DocsHeader.astro',
        PageTitle: './src/DocsTitle.astro',
        MobileMenuFooter: './src/DocsFooter.astro',
        Head: './src/Head.astro',
        SiteTitle: './src/Brand.astro',
        ThemeProvider: '@locker-room-tools/web-kit/ThemeProvider.astro',
        ThemeSelect: '@locker-room-tools/web-kit/ThemeButton.astro',
      },
      sidebar: [
        { label: 'Getting started', items: ['docs', 'docs/install'] },
        { label: 'Working with Compose', items: ['docs/compose', 'docs/bundles', 'docs/history'] },
        { label: 'Reference', items: ['docs/presets', 'docs/preset-authoring', 'docs/integrations'] },
      ],
    }),
  ],
});
