import { fileInfo, fileKinds, slugify, validateNewPath } from './workbenchFiles';

// A layer is one source of what agents follow in a project: its own rules, a
// shared subharness, or the harness every project uses.
export const isShared = (layer) => layer.id.startsWith('shared/');

export const fileKey = (layer, path) => layer + ':' + path;

export function parseKey(key) {
  const at = key.indexOf(':');
  return at < 0 ? { layer: '', path: key } : { layer: key.slice(0, at), path: key.slice(at + 1) };
}

/** Short project names, with the owner or host when two of them would look alike. */
export function projectNames(ids) {
  const last = (id, parts) => id.split('/').slice(-parts).join('/');
  const unique = (id, parts) => !ids.some((other) => other !== id && last(other, parts) === last(id, parts));
  return ids.map((id) => (unique(id, 1) ? last(id, 1) : unique(id, 2) ? last(id, 2) : id));
}

// A checkout with no remote opens in the plain project page, which keys an edit
// by its path alone. Both pages show the same edits to the checkout's files.
export const layeredDraft = (path, item) => ({
  layer: 'checkout',
  path,
  content: item.content,
  before: item.before,
  base: item.file?.revision || '',
  executable: item.file?.executable,
});
export const plainDraft = (item) => {
  const existed = item.before !== undefined;
  const file = { path: item.path, source: 'repository', revision: item.base, executable: item.executable };
  return { content: item.content, before: item.before, existed, file: existed ? file : undefined };
};

export function listNames(names) {
  return names.length < 2 ? names.join('') : names.slice(0, -1).join(', ') + ' and ' + names.at(-1);
}

/** 'skills/set-up-tests' as shown in a sentence. */
export function itemName(item) {
  const [folder, name] = item.split('/');
  return (folder === 'skills' ? 'a skill' : folder === 'tools' ? 'a tool' : 'a file') + ' named “' + name + '”';
}

const rulesPath = (layer) => (layer.id === 'project' ? 'project.md' : 'rules.md');

/** A layer's rules are instructions, whatever a harness release calls that path. */
export function layerFileInfo(file) {
  const info = fileInfo(file);
  const name = { 'project.md': 'Project rules', 'rules.md': 'Rules' }[file.path];
  if (!name) return info;
  const title = typeof file.content === 'string' ? info.title : name;
  return { ...info, kind: 'instructions', group: fileKinds.instructions[1], title };
}

/** Where a new file can go in a layer. Agents read only these folders. */
export function layerPlace(layer, files) {
  const rules = rulesPath(layer);
  const hasRules = files.some((file) => file.path === rules);
  return {
    id: layer.id,
    title: layer.title,
    files,
    kinds: [...(hasRules ? [] : ['instructions']), 'skill', 'guide', 'tool'],
    path(kind, name) {
      if (kind === 'instructions') return rules;
      const slug = slugify(name);
      return slug && { skill: 'skills/' + slug + '/SKILL.md', guide: 'documents/' + slug + '.md', tool: 'tools/' + slug + '.py' }[kind];
    },
    issue(path) {
      if (path === rules) return hasRules ? 'This subharness already has rules.' : '';
      return (
        validateNewPath(path, files) ||
        (/^(?:skills|documents|tools)\/./.test(path) ? '' : 'Start the path with skills/, documents/ or tools/.')
      );
    },
  };
}
