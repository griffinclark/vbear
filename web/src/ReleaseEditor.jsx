import { useEffect, useRef, useState } from 'react';
import { Dialog } from './Dialog';

export function ReleaseEditor({ busy, forPrimary, onClose, onPublish }) {
  const [name, setName] = useState('');
  const [content, setContent] = useState('');
  const [error, setError] = useState('');
  const [discard, setDiscard] = useState(false);
  const editor = useRef(null);
  const keepEditing = useRef(null);
  const dirty = Boolean(name || content);
  const canPublish = name.trim() && content.trim();

  function resume() {
    setDiscard(false);
    requestAnimationFrame(() => editor.current?.focus());
  }
  function close() {
    if (busy) return;
    if (discard) resume();
    else if (dirty) setDiscard(true);
    else onClose();
  }
  useEffect(() => {
    if (discard) keepEditing.current?.focus();
  }, [discard]);
  useEffect(() => {
    if (!dirty) return undefined;
    const leave = (event) => { event.preventDefault(); event.returnValue = ''; };
    window.addEventListener('beforeunload', leave);
    return () => window.removeEventListener('beforeunload', leave);
  }, [dirty]);
  async function publish(event) {
    event.preventDefault(); setError('');
    try { await onPublish({ name: name.trim(), content }); }
    catch (cause) { setError(cause.message); }
  }

  return <Dialog title={discard ? 'Discard this edit?' : 'Create a harness'} onClose={close}>
    {discard ? <>
      <p>Your unpublished changes will be lost.</p>
      <div className="form-actions">
        <button ref={keepEditing} onClick={resume}>Keep editing</button>
        <button onClick={onClose}>Discard edit</button>
      </div>
    </> : <form onSubmit={publish} className="edit-form create-form">
        <label className="field">Harness name<input autoFocus required maxLength={512} value={name} onChange={(event) => setName(event.target.value)} placeholder="e.g. Atlas engineering" /></label>
        <label className="field">First instruction<textarea ref={editor} required value={content} onChange={(event) => setContent(event.target.value)} placeholder="What should your coding agent do in every repository?" /></label>
        <p className="creation-note">Your instruction goes in <code>AGENTS.md</code> in release 1.0.0.</p>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="form-actions">
        <button type="button" disabled={busy} onClick={close}>Cancel</button>
        <button className="primary" disabled={busy || !canPublish}>{busy ? 'Publishing…' : forPrimary ? 'Publish and use as primary' : 'Publish first release'}</button>
      </div>
    </form>}
  </Dialog>;
}
