import { useState } from 'react';

/** A project whose folder is gone. Someone can point to its new folder or take it off the list. */
export function MissingProject({ row, detail, edited, onSettle, onRetry }) {
  const [to, setTo] = useState('');
  const [working, setWorking] = useState(false);
  const [error, setError] = useState('');
  async function settle(folder) {
    if (working) return;
    setWorking(true);
    setError('');
    try {
      await onSettle(row, folder);
    } catch (cause) {
      setError(cause.message);
      setWorking(false);
    }
  }
  return (
    <section className="bench-body">
      <h2>
        Can’t find <span className="name">{row.name}</span>
      </h2>
      <p>{detail}</p>
      <p className="project-path">{row.id}</p>
      <form
        className="missing-project"
        onSubmit={(event) => {
          event.preventDefault();
          if (to.trim()) settle(to.trim());
        }}
      >
        <label className="field">
          <span>New folder</span>
          <input
            required
            value={to}
            onChange={(event) => setTo(event.target.value)}
            placeholder="/path/to/repository"
            spellCheck={false}
          />
        </label>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <div className="missing-actions">
          <button className="primary" disabled={working || !to.trim()}>
            Use this folder
          </button>
          <button type="button" disabled={working} onClick={() => settle()}>
            Remove from the list
          </button>
          <button type="button" disabled={working} onClick={onRetry}>
            Look again
          </button>
        </div>
        {edited && <p>Removing it also discards your unsaved edits to it.</p>}
      </form>
    </section>
  );
}
