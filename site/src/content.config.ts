import { defineCollection } from 'astro:content';
import { glob } from 'astro/loaders';
import { docsSchema } from '@astrojs/starlight/schema';

export const collections = {
  docs: defineCollection({
    loader: glob({
      base: '../docs',
      pattern: ['index.md', 'guide/*.md'],
      generateId: ({ entry }) => entry === 'index.md' ? 'docs' : entry.replace(/^guide\//, 'docs/').replace(/\.md$/, ''),
    }),
    schema: docsSchema(),
  }),
};
