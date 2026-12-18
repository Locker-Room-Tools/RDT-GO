import { readFileSync, readdirSync } from 'node:fs';
import type { APIRoute } from 'astro';

const schemas = '../docs/schemas/';

export function getStaticPaths() {
  return readdirSync(schemas).filter(file => file.endsWith('.json')).map(file => ({ params: { file } }));
}

export const GET: APIRoute = ({ params }) =>
  new Response(readFileSync(schemas + params.file, 'utf8'), {
    headers: { 'Content-Type': 'application/json' },
  });
