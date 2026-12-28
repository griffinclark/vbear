// Each place in the editor has its own address: a file, a project or a version.

const views = ['skill', 'setup', 'history', 'installations'];

export function readPlace() {
  const query = new URLSearchParams(window.location.search);
  const repository = new URLSearchParams(window.location.hash.slice(1)).get('repo') || '';
  const view = query.get('view');
  const edition = ['library', 'release'].includes(view) || query.has('release');
  return {
    scope: repository
      ? 'repository'
      : views.includes(view)
        ? view
        : edition
          ? 'edition'
          : 'primary',
    repository,
    digest: query.get('release') || '',
    file: query.get('file') || '',
  };
}

export function addressOf({ scope, repository, digest, file }) {
  const url = new URL(window.location.href);
  for (const key of ['file', 'release', 'view']) url.searchParams.delete(key);
  url.hash = scope === 'repository' ? new URLSearchParams({ repo: repository }) : '';
  if (scope === 'edition') url.searchParams.set('view', 'release');
  else if (views.includes(scope)) url.searchParams.set('view', scope);
  if (digest) url.searchParams.set('release', digest);
  if (file) url.searchParams.set('file', file);
  return url.href;
}

/** Whether there is room for the pads or for one file, but not for both. */
export const oneColumn = () => window.matchMedia('(max-width: 760px)').matches;
