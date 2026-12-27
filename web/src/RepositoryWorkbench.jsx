import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Dialog } from './Dialog';
import { WorkbenchFiles } from './WorkbenchFiles';
import { validateWorkbenchFile } from './lib/workbenchFiles';
import { RepositoryContents } from './ProjectWorkspace';
import { FileDiff } from './NotebookReview';

const emptyDraft = new Map();

export function RepositoryWorkbench({
  client,
  row,
  index,
  drafts = emptyDraft,
  onDraft,
  onBusy,
  onPrimary,
  onRegister,
  initialPath,
  onSelectFile,
  hint,
  onRefresh,
}) {
  const [view, setView] = useState(null);
  const [attempt, setAttempt] = useState(0);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [review, setReview] = useState(null);
  const [working, setWorking] = useState(false);
  const [conflict, setConflict] = useState(null);
  const [reloadId, setReloadId] = useState(0);
  const locked = useRef(false);
  const id = row.id;
  const refresh = () => {
    setView(null);
    setAttempt((value) => value + 1);
  };
  useEffect(() => {
    let active = true;
    setError('');
    client
      .repositoryView(id)
      .then((next) => {
        if (active) setView(next);
      })
      .catch((cause) => {
        if (active) setError(cause.message);
      });
    return () => {
      active = false;
    };
  }, [client, id, attempt, row.revision, index.primary]);
  const release = useMemo(() => ({ name: row.name, files: view?.documents || [] }), [row.name, view]);
  const changes = useMemo(
    () => new Map(Array.from(drafts, ([path, item]) => [path, item.content])),
    [drafts],
  );
  const load = useCallback(
    async (path) => {
      const file = await client.readRepositoryFile(id, path);
      const entry = view?.documents?.find((item) => item.path === path);
      if (!entry || entry.revision !== file.revision || entry.source !== file.source)
        throw new Error('This file changed. Refresh the repository to load its current revision.');
      return file;
    },
    [client, id, view],
  );
  const owns = (path) => !release.files.some((entry) => entry.path === path && entry.source !== 'repository');
  function edit(path, text, original) {
    const previous = drafts.get(path);
    const file = previous?.file || original || release.files.find((item) => item.path === path);
    const exists = previous?.existed ?? release.files.some((item) => item.path === path);
    const before = previous?.before ?? (exists ? file?.content : undefined);
    if (exists && typeof before !== 'string') return;
    onDraft(
      id,
      path,
      exists && before === text
        ? null
        : {
            content: text,
            before,
            existed: exists,
            file,
          },
    );
  }
  const selected = drafts.get(review);
  const issue = selected ? validateWorkbenchFile(review, selected.content, selected.before) : '';
  function close() {
    if (!locked.current) {
      setReview(null);
      setError('');
      setConflict(null);
    }
  }
  async function save() {
    if (!selected || issue || locked.current) return;
    const path = review,
      draft = selected;
    locked.current = true;
    setWorking(true);
    onBusy(true);
    setError('');
    try {
      try {
        await client.saveRepositoryFile(
          id,
          path,
          draft.content,
          draft.file?.revision || '',
          draft.file?.executable,
        );
      } catch (cause) {
        if (cause.status && cause.status < 500 && ![409, 412].includes(cause.status)) throw cause;
        const observed = await client.readRepositoryFile(id, path).catch(() => null);
        if (
          observed?.source !== 'repository' ||
          observed.content !== draft.content ||
          Boolean(observed.executable) !== Boolean(draft.file?.executable)
        )
          throw cause;
      }
      onDraft(id, path, null);
      setReview(null);
      setConflict(null);
      setNotice('Saved ' + path + ' to ' + row.name + '.');
      refresh();
    } catch (cause) {
      setError(cause.message);
      if ([409, 412].includes(cause.status)) {
        try {
          const latest = await client.repositoryView(id);
          const entry = latest.documents?.find((f) => f.path === path);
          const file = entry ? await client.readRepositoryFile(id, path) : null;
          setConflict({ view: latest, file });
        } catch (readError) {
          setError(cause.message + ' ' + readError.message);
        }
      }
    } finally {
      locked.current = false;
      setWorking(false);
      onBusy(false);
    }
  }
  if (!view)
    return (
      <div className="bench-empty">
        {error ? (
          <p role="alert">
            {error} <button onClick={refresh}>Retry</button>
          </p>
        ) : (
          <p role="status">Opening repository extension…</p>
        )}
      </div>
    );
  if (!view.documents)
    return (
      <div className="bench-body">
        <RepositoryContents
          path={id}
          enrolled={row.mode === 'personal'}
          primary={index.primary}
          client={client}
          onRegister={onRegister}
          onPrimary={onPrimary}
        />
      </div>
    );
  const writable = row.mode === 'personal';
  return (
    <>
      <div className="extension-actions">
        {row.mode !== 'personal' && (
          <button onClick={() => onRegister(id)}>Use personal harness</button>
        )}
        {writable && !index.primary && <button onClick={onPrimary}>Choose primary harness</button>}
        {Array.from(drafts.keys()).map((path) => (
          <button
            key={path}
            onClick={() => {
              setReview(path);
              setConflict(null);
              setError('');
            }}
          >
            Review edit · {path}
          </button>
        ))}
        {notice && <span role="status">{notice}</span>}
        {hint && <span>{hint}</span>}
        <button
          className="text-button"
          onClick={() => {
            refresh();
            onRefresh?.();
          }}
        >
          Refresh repository
        </button>
      </div>
      <WorkbenchFiles
        key={reloadId}
        release={release}
        editable={writable}
        changes={changes}
        initialPath={initialPath}
        onSelectFile={onSelectFile}
        loadFile={load}
        canEditFile={owns}
        onChange={edit}
        readOnlyNote={(path) => {
          const origin = release.files.find((f) => f.path === path)?.source;
          if (origin === 'primary')
            return (
              <button className="text-button" onClick={() => onPrimary(path)}>
                Open in primary harness
              </button>
            );
        }}
      />
      {review && selected && (
        <Dialog title={'Review ' + review} onClose={close}>
          <p>
            Only in <strong>{row.name}</strong>
          </p>
          <FileDiff before={selected.before ?? ''} after={selected.content} />
          {issue && <p role="alert">{issue}</p>}
          {error && (
            <p className="error" role="alert">
              {error}
            </p>
          )}
          {conflict && (
            <section>
              <h3>Current repository version</h3>
              <pre className="skill-source">{conflict.file?.content ?? '(file absent)'}</pre>
              {(!conflict.file || conflict.file.source === 'repository') && (
                <button
                  onClick={() => {
                    onDraft(id, review, {
                      ...selected,
                      file: conflict.file,
                      before: conflict.file?.content,
                      existed: Boolean(conflict.file),
                    });
                    setView(conflict.view);
                    setConflict(null);
                    setError('');
                    setReloadId((n) => n + 1);
                  }}
                >
                  Use this base for my edit
                </button>
              )}
            </section>
          )}
          <div className="form-actions">
            <button
              disabled={working}
              onClick={() => {
                onDraft(id, review, null);
                close();
              }}
            >
              Discard edit
            </button>
            <button disabled={working} onClick={close}>
              Back
            </button>
            <button className="primary" disabled={working || Boolean(issue || conflict)} onClick={save}>
              {working ? 'Saving…' : 'Save to ' + row.name}
            </button>
          </div>
        </Dialog>
      )}
    </>
  );
}
