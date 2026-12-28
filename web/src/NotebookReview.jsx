import { useEffect, useMemo, useRef, useState } from 'react';
import { structuredPatch } from 'diff';
import './notebook-review.css';

function nextVersion(current) {
  const tail = /\d+$/.exec(current);
  const proposed = tail
    ? current.slice(0, tail.index) + String(BigInt(tail[0]) + 1n).padStart(tail[0].length, '0')
    : current + '-2';
  return proposed.length <= 512 ? proposed : '';
}

// Trim identical *complete* lines. An edit near the end of a large guide
// should cost one scan, with only the edited neighborhood entering the diff.
function changedSpan(before, after) {
  let start = 0;
  let offset = 0;
  const limit = Math.min(before.length, after.length);
  for (let i = 0; i < limit && before[i] === after[i]; i++) {
    if (before[i] === '\n') { start = i + 1; offset++; }
  }
  let oldEnd = before.length;
  let newEnd = after.length;
  for (let i = before.length - 1, j = after.length - 1;
    i >= start && j >= start && before[i] === after[j]; i--, j--) {
    if (before[i] === '\n') { oldEnd = i + 1; newEnd = j + 1; }
  }
  return { before: before.slice(start, oldEnd), after: after.slice(start, newEnd), offset };
}

function compare(before, after) {
  const span = changedSpan(before, after);
  if (Math.max(span.before.length, span.after.length) <= 256 * 1024) {
    const patch = structuredPatch('', '', span.before, span.after, '', '', {
      context: 1, maxEditLength: 256, timeout: 80,
    });
    if (patch) return { hunks: patch.hunks, offset: span.offset };
  }
  return span;
}

function SourceExcerpt({ label, text }) {
  const [expanded, setExpanded] = useState(false);
  return <details className="review-excerpt" onToggle={(event) => setExpanded(event.currentTarget.open)}>
    <summary>{label}</summary>
    {expanded && <pre aria-label={label} tabIndex={0}>{text || '(empty)'}</pre>}
  </details>;
}

export function FileDiff({ before, after, previousLabel = 'Published text', nextLabel }) {
  const diff = useMemo(() => compare(before, after), [before, after]);
  if (!diff.hunks) return <div className="review-large-diff">
    <small>Changed text from line {diff.offset + 1}</small>
    <SourceExcerpt label={previousLabel} text={diff.before} />
    <SourceExcerpt label={nextLabel || 'Draft text'} text={diff.after} />
  </div>;
  return <div className="review-patch" role="region" tabIndex={0} aria-label={previousLabel + ' compared with ' + (nextLabel || 'your draft')}>
    {diff.hunks.map((hunk, i) => <div key={i}>
      <div className="review-lines">Line {diff.offset + Math.max(1, hunk.newStart || hunk.oldStart)}</div>
      {hunk.lines.map((line, j) => <div key={j} className={'review-line ' + (line[0] === '+' ? 'added' : line[0] === '-' ? 'removed' : '')}>
        <span className="sr">{line[0] === '+' ? 'Added ' : line[0] === '-' ? 'Removed ' : ''}</span>
        <span className="review-marker" aria-hidden="true">{line[0]}</span>
        <code>{line.slice(1).replace(/\r$/, '␍')}</code>
      </div>)}
    </div>)}
  </div>;
}

function ChangedFile({ path, before, after, initiallyOpen, conflict, disabled, resolve }) {
  const [open, setOpen] = useState(initiallyOpen || Boolean(conflict));
  return <details className="review-file" open={open} onToggle={(event) => setOpen(event.currentTarget.open)}>
    <summary><code>{path}</code>{conflict && <span>Conflict</span>}</summary>
    {open && <div className="review-file-body">
      {conflict?.latest === null ? <>
        <p>The latest release removed this file.</p>
        <SourceExcerpt label="Your draft" text={after} />
      </> : <>
        {conflict && <p>Compare the latest release with your draft.</p>}
        <FileDiff before={conflict ? conflict.latest : before} after={after}
          previousLabel={conflict ? 'Latest release' : 'Published text'} />
      </>}
      {conflict && <div className="review-resolution">
        <button type="button" disabled={disabled} onClick={() => resolve(path, false)}>Use latest</button>
        {conflict.latest !== null && <button type="button" disabled={disabled} onClick={() => resolve(path, true)}>Keep my draft</button>}
      </div>}
    </div>}
  </details>;
}

export function NotebookReview({
  release, changes, primaryVersion, currentEdition, allowAdopt = false, busy, stale, onClose, onPublish, onDiscard,
  onReconcile, conflicts = [], onResolve,
}) {
  const [enteredVersion, setVersion] = useState(null);
  const [error, setError] = useState('');
  const [operation, setOperation] = useState('');
  const [adopt, setAdopt] = useState(allowAdopt);
  const [discard, setDiscard] = useState(false);
  const working = useRef(false);
  const versionInput = useRef(null);
  const keepDraft = useRef(null);
  const discardButton = useRef(null);
  const page = useRef(null);
  const locked = Boolean(busy || operation);
  const version = enteredVersion ?? nextVersion(release.version);
  const changed = useMemo(() => {
    const originals = new Map(release.files.map((file) => [file.path, file.content]));
    return Array.from(changes, ([path, after]) => ({ path, before: originals.get(path) ?? '', after }))
      .filter((file) => !originals.has(file.path) || file.before !== file.after);
  }, [release.files, changes]);
  const byPath = new Map(conflicts.map((conflict) => [conflict.path, conflict]));

  useEffect(() => { page.current.focus({ preventScroll: true }); }, []);
  useEffect(() => { if (discard) keepDraft.current?.focus(); }, [discard]);
  function keepReviewing() {
    setDiscard(false);
    requestAnimationFrame(() => discardButton.current?.focus());
  }
  function close() {
    if (busy || working.current) return;
    if (discard) keepReviewing();
    else onClose();
  }
  const latestClose = useRef(close);
  latestClose.current = close;
  useEffect(() => {
    function leave(event) {
      if (event.key !== 'Escape' || event.isComposing || document.querySelector('dialog[open]')) return;
      event.preventDefault();
      latestClose.current();
    }
    window.addEventListener('keydown', leave);
    return () => window.removeEventListener('keydown', leave);
  }, []);
  async function run(name, action) {
    if (busy || working.current) return;
    working.current = true;
    setOperation(name);
    setError('');
    try { await action(); }
    catch (cause) {
      setError(cause?.message || 'The request failed. Your draft is still here.');
      if (cause?.code === 'harness_version_conflict' || /version.*exists/i.test(cause?.message || '')) {
        requestAnimationFrame(() => versionInput.current?.focus());
      }
    } finally {
      working.current = false;
      setOperation('');
    }
  }
  function publish(event) {
    event.preventDefault();
    if (stale || conflicts.length || !changed.length) return;
    if (!version.trim() || version.trim() === release.version) {
      setError('Enter a new version for this release.');
      versionInput.current?.focus();
      return;
    }
    void run('publish', () => allowAdopt ? onPublish(version.trim(), adopt) : onPublish(version.trim()));
  }
  return <section ref={page} className="wb-screen wb-review" aria-labelledby="review-title" tabIndex={-1}>
    <div className="wb-bar">
      <h2 id="review-title">{discard ? 'Discard draft?' : 'Review changes'}</h2>
    </div>
    {discard ? <>
      <div className="wb-page"><p>Discard your unpublished changes to {release.name}?</p></div>
      <div className="wb-foot">
        <button className="wb-key" ref={keepDraft} onClick={keepReviewing}>Keep draft</button>
        <button className="wb-key" onClick={onDiscard}>Discard draft</button>
      </div>
    </> : <form className="notebook-review" onSubmit={publish}>
      <div className="wb-page">
        <p className="review-impact">Create a version of <strong>{release.name}</strong> from {release.version}.</p>
        {currentEdition && <p>Your latest version is {currentEdition.name} {currentEdition.version}. This new version starts with all files from {release.name} {release.version}.</p>}
        {changed.length ? <div className="review-files">{changed.map((file, index) =>
          <ChangedFile {...file} key={file.path + (byPath.has(file.path) ? ':conflict' : ':review')}
            initiallyOpen={index < 5} conflict={byPath.get(file.path)} disabled={locked || !onResolve}
            resolve={(path, keepMine) => run('resolve', () => onResolve(path, keepMine))} />
        )}</div> : <p>All edits match the saved release.</p>}
        {stale && !conflicts.length && <div className="review-stale">
          <p>A newer release was published. Your draft is still here.</p>
          {onReconcile && <button type="button" disabled={locked} onClick={() => run('reconcile', onReconcile)}>
            {operation === 'reconcile' ? 'Checking…' : 'Check latest release'}
          </button>}
        </div>}
      </div>
      <div className="review-publish">
        <label className="review-version"><span>New version</span><input ref={versionInput} required maxLength={512}
          placeholder="e.g. 1.4.1" value={version} disabled={locked} onChange={(event) => { setVersion(event.target.value); setError(''); }} /></label>
        <div>
          {allowAdopt ? <label className="adopt-version"><input type="checkbox" checked={adopt} disabled={locked} onChange={(event) => setAdopt(event.target.checked)} />Use this version as my primary harness</label> : null}
          {primaryVersion && <p>{allowAdopt && adopt ? 'Repositories following your primary will use this version.' : 'Your primary stays on ' + primaryVersion + '.'} Pinned repositories keep their selected releases.</p>}
        </div>
        {error && <p role="alert" className="wb-error">{error}</p>}
      </div>
      <div className="wb-foot">
        <button type="button" className="review-discard" ref={discardButton} disabled={locked || !changed.length} onClick={() => setDiscard(true)}>Discard draft…</button>
        <button type="button" className="wb-key" disabled={locked} onClick={close}>Back to editing</button>
        <button className="wb-key wb-go" disabled={locked || stale || Boolean(conflicts.length) || !changed.length}>{operation === 'publish' ? 'Publishing…' : allowAdopt && adopt ? 'Publish and use as primary' : 'Publish new release'}</button>
      </div>
    </form>}
  </section>;
}
