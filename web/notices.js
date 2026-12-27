import { existsSync, readFileSync, readdirSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';

// The licenses of everything inside vbear travel with it as NOTICE.txt. The
// list comes from the modules in this build, so it can't fall behind.
export function notices() {
  const roots = new Set();
  let project;
  const add = (id) => {
    const file = resolve(project, id.replace(/^\0/, '').split('?')[0]);
    if (!file.includes('/node_modules/')) return;
    let folder = dirname(file);
    while (!isPackage(folder)) folder = dirname(folder);
    roots.add(folder);
  };
  return {
    name: 'vbear-notices',
    apply: 'build',
    configResolved({ root }) { project = root; },
    moduleParsed({ id }) { add(id); },
    generateBundle(_, bundle) {
      // Fonts arrive through CSS, so they are files here and not modules.
      for (const file of Object.values(bundle)) (file.originalFileNames ?? []).forEach(add);
      const sections = [...roots].map(describe).sort();
      const source = [
        'vbear is MIT licensed. It includes the software below.',
        readFileSync(new URL('./notices/go.txt', import.meta.url), 'utf8').trim(),
        'The editor inside vbear includes these packages.',
        ...sections,
      ].join('\n\n') + '\n';
      this.emitFile({ type: 'asset', fileName: 'NOTICE.txt', source });
    },
  };
}

function isPackage(folder) {
  const file = join(folder, 'package.json');
  return existsSync(file) && Boolean(JSON.parse(readFileSync(file, 'utf8')).version);
}

function describe(folder) {
  const info = JSON.parse(readFileSync(join(folder, 'package.json'), 'utf8'));
  const name = readdirSync(folder).find((file) => /^licen[cs]e/i.test(file));
  const text = name ? readFileSync(join(folder, name), 'utf8').trim() : author(info);
  if (!info.license) throw new Error(`${info.name} names no license`);
  return `== ${info.name} ${info.version} (${info.license})\n\n${text}`;
}

function author(info) {
  const person = typeof info.author === 'string' ? info.author : info.author?.name;
  if (!person) throw new Error(`${info.name} has no license file or author`);
  return `Copyright (c) ${person.replace(/\s*<[^>]*>/, '')}`;
}
