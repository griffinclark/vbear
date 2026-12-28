import { frontmatter } from './workbenchFiles';

const base = '/api/v1/harness-library';

async function request(path, { method = 'GET', body } = {}) {
  const response = await fetch(base + path, {
    method,
    headers: { accept: 'application/json', ...(body === undefined ? {} : { 'content-type': 'application/json' }) },
    body: body === undefined ? undefined : JSON.stringify(body),
    credentials: 'same-origin', cache: 'no-store', redirect: 'error', referrerPolicy: 'no-referrer',
  });
  const json = /^application\/json\b/i.test(response.headers.get('content-type') ?? '');
  const result = json ? await response.json() : null;
  if (!response.ok) {
    const message = result?.detail || (response.status === 401 ? 'This page is out of date. Run vbear harness ui again.' : 'Request failed with ' + response.status);
    throw Object.assign(new Error(message), { status: response.status, gone: result?.gone });
  }
  return result;
}

/** Whether this page comes from the vbear program on this computer. */
export async function detectLocalRuntime() {
  try {
    return (await request('/runtime'))?.local === true;
  } catch {
    return false;
  }
}

export function createLibraryClient() {
  const post = (path, body) => request(path, { method: 'POST', body });
  const repository = (action, body) => post('/repositories/' + action, body);
  let runtime;
  const about = () => (runtime ??= request('/runtime').catch((cause) => { runtime = undefined; throw cause; }));
  // The program that vbear skill add started ends by itself.
  const skill = (route, body) => post('/skills/' + route, body).catch((cause) => {
    if (cause.status) throw cause;
    throw new Error('vbear isn’t running anymore. Run vbear harness ui to open it again.');
  });
  return {
    index: () => request(''),
    setup: () => request('/setup'),
    // `part` is harness, project or agent.
    setUp: (part, body = {}) => post('/setup/' + part, body),
    history: () => request('/history'),
    read: (digest) => request('/releases/' + encodeURIComponent(digest)),
    publish: (previous, release) => post('/releases', { base: previous, release }),
    selectPrimary: (previous, digest) => post('/primary', { base: previous, digest }),
    registerRepository: (path) => repository('register', { path }),
    // Both are only for a project whose folder is gone.
    removeMissing: (path) => repository('remove', { path }),
    moveMissing: (path, to) => repository('move', { path, to }),
    repo: (action, path, digest) => repository(action, { path, digest }),
    repositoryView: (path) => repository('view', { path }),
    saveSkill: (path, name, content, revision) => repository('skill', { path, name, content, base: revision }),
    readRepositoryFile: (path, file) => repository('document', { path, file }),
    saveRepositoryFile: (path, file, content, revision, executable = false) =>
      repository('save-document', { path, file, content, base: revision, executable }),
    // Null when the vbear program that serves this page has no project layers.
    projectLayers: async (path) => {
      return (await about()).layers ? repository('layers', { path }) : null;
    },
    readLayerFile: (path, layer, file) => repository('layers/document', { path, layer, file }),
    switchLayers: (path, seen, on, off) => repository('layers/switch', { path, repository: seen, on, off }),
    saveLayerFile: (path, seen, edit) => repository('layers/save', { path, repository: seen, ...edit }),
    skills: {
      // The file that vbear skill add asks about: null when there is none, and
      // undefined when this program can't add skills.
      pending: async () => ((await about()).skills ? request('/skills/pending') : undefined),
      list: async () => ((await about()).skills ? (await request('/skills')).skills : []),
      preview: (file) => skill('preview', file),
      add: (choice) => skill('add', choice),
      remove: (name, targets) => skill('remove', { name, targets }),
      undo: (id) => skill('undo', { id }),
      close: (reason) => skill('close', { reason }),
      // The page is going away, or reloading.
      leave: () => navigator.sendBeacon(base + '/skills/close', new Blob([JSON.stringify({ reason: 'leave' })], { type: 'application/json' })),
    },
  };
}

export function exportRelease(release) {
  const url = URL.createObjectURL(new Blob([JSON.stringify(release, null, 2) + '\n'], { type: 'application/json' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = 'vbear-harness-' + release.version.replace(/[^a-zA-Z0-9._-]/g, '-') + '.json';
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function describeFile(path) {
  if (path === 'AGENTS.md') return { group: 'Instructions', title: 'Agent instructions' };
  if (path === 'lifecycle.md') return { group: 'Instructions', title: 'Development lifecycle' };
  const parts = path.split('/');
  const name = parts.at(-1);
  if (name === 'SKILL.md' && parts.length > 1) {
    return { group: 'Skills', title: humanize(parts.at(-2)) };
  }
  if (name.endsWith('.md') || name.endsWith('.txt')) {
    return { group: 'Guides', title: humanize(name.replace(/\.(md|txt)$/i, '')) };
  }
  if (/\.(py|sh|js|cjs|mjs|ts)$/.test(name)) return { group: 'Tools', title: name };
  return { group: 'Other files', title: name };
}

function humanize(value) {
  const title = value.replace(/[-_]/g, ' ');
  return title.length ? title[0].toUpperCase() + title.slice(1) : title;
}

export function markdownText(content) {
  return content.slice(frontmatter(content)?.end ?? 0);
}

export function fileLink(path, href, files) {
  if (!href || /^[a-z][a-z0-9+.-]*:|^\/\/|^\//i.test(href)) return null;
  try {
    const to = new URL(href, new URL(path.split('/').map(encodeURIComponent).join('/'), 'https://vbear.invalid/'));
    const target = decodeURIComponent(to.pathname.slice(1));
    return files.some((file) => file.path === target) ? target : null;
  } catch {
    return null;
  }
}
