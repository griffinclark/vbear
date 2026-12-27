import { useState } from 'react';
import { CheckCheck, FolderGit2, Plus, RotateCcw } from 'lucide-react';
import { Dialog } from './Dialog';
import { LaunchCommand } from './LaunchCommand';

export function RepositoryDialog({ action, repo, release, digest, busy, onAction, onClose }) {
  const [path, setPath] = useState(repo?.path ?? '');
  const [error, setError] = useState('');
  const installing = action === 'install';
  const verifying = action === 'verify';
  async function submit(event) {
    event.preventDefault(); setError('');
    try {
      await onAction(action, path.trim(), digest);
      onClose();
    } catch (cause) { setError(cause.message); }
  }
  return <Dialog title={installing ? 'Install harness' : verifying ? 'Verify installation' : 'Roll back installation'} onClose={() => !busy && onClose()}>
    <form onSubmit={submit}>
      <p>{installing ? 'Install ' + release.name + ' ' + release.version + ' into this local repository.' :
        verifying ? 'Check the installed files against their recorded release.' : 'Restore the files saved before this installation.'}</p>
      <label className="field">Repository path<input autoFocus required value={path} readOnly={!installing || Boolean(repo)} onChange={(event) => setPath(event.target.value)} placeholder="/path/to/repository" /></label>
      {error && <p role="alert" className="error">{error}</p>}
      <div className="form-actions">
        <button type="button" disabled={busy} onClick={onClose}>Cancel</button>
        <button className="primary" disabled={busy || !path.trim()}>{busy ? 'Working…' : installing ? 'Install release' : verifying ? 'Verify files' : 'Roll back'}</button>
      </div>
    </form>
  </Dialog>;
}

export function Repositories({ index, current, onLibrary, onAction, busy }) {
  const [dialog, setDialog] = useState(null);
  const repos = (index.repositories ?? []).filter((repo) => repo.digest);
  const digest = current?.digest ?? '';
  function open(action, repo) {
    setDialog({ action, repo, release: current, digest: action === 'install' ? digest : repo.digest });
  }
  if (!digest) return <div className="empty"><FolderGit2 size={32} /><h2>No harness to install yet</h2>
    <p>Create your first harness or import a release in the harness editor.</p><button onClick={onLibrary}>Open harness editor</button></div>;
  return <><div className="section-head"><h2>Installed repositories</h2><button className="primary" disabled={busy} onClick={() => open('install')}><Plus size={16} />Install in repository</button></div>
    {repos.length ? <ul className="records">{repos.map((repo) => {
      const installed = index.releases.find((item) => item.digest === repo.digest);
      return <li key={repo.path}><FolderGit2 /><div className="record-title"><strong>{repo.path.split('/').filter(Boolean).at(-1) || repo.path}</strong><code>{repo.path}</code></div><span className="version">{installed?.version || repo.digest.slice(0, 12)}</span><div className="row-actions">
        {repo.digest !== digest && <button disabled={busy} onClick={() => open('install', repo)}>Update</button>}
        <button disabled={busy} onClick={() => open('verify', repo)}><CheckCheck size={16} />Verify</button>
        <button disabled={busy} onClick={() => open('rollback', repo)}><RotateCcw size={14} />Roll back</button>
      </div><LaunchCommand path={repo.path} /></li>;
    })}</ul> : <div className="empty"><FolderGit2 size={32} /><h3>No repositories installed yet</h3><p>Install a release to use its guidance and tools in a local checkout.</p></div>}
    {dialog && <RepositoryDialog {...dialog} busy={busy} onClose={() => setDialog(null)} onAction={onAction} />}
  </>;
}
