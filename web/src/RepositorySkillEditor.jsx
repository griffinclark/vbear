import { useEffect, useRef, useState } from 'react';
import { Dialog } from './Dialog';

function skillSlug(title) {
  return title.trim().toLowerCase().replace(/\s+/g, '-');
}

export function RepositorySkillEditor({ skill, path, repositoryName, client, onSaved, onClose }) {
  const [name, setName] = useState(skill?.name || '');
  const [description, setDescription] = useState('');
  const [content, setContent] = useState(skill?.content || '');
  const [base, setBase] = useState(skill?.revision || '');
  const [error, setError] = useState('');
  const [latest, setLatest] = useState(null);
  const [busy, setBusy] = useState(false);
  const [discard, setDiscard] = useState(false);
  const editField = useRef(null);
  const keepEditing = useRef(null);
  const slug = skill ? skill.name : skillSlug(name);
  const validName = slug.length <= 64 && /^[a-z0-9]+(-[a-z0-9]+)*$/.test(slug);
  const dirty = skill ? content !== skill.content : Boolean(name || description || content);
  const valid = content.trim() && (skill || (validName && description.trim()));
  useEffect(() => {
    if (!dirty) return;
    const leave = (event) => { event.preventDefault(); event.returnValue = ''; };
    window.addEventListener('beforeunload', leave);
    return () => window.removeEventListener('beforeunload', leave);
  }, [dirty]);
  useEffect(() => {
    if (discard) keepEditing.current?.focus();
  }, [discard]);
  function resume() {
    setDiscard(false);
    requestAnimationFrame(() => editField.current?.focus());
  }
  function close() {
    if (busy) return;
    if (discard) resume();
    else if (dirty) setDiscard(true);
    else onClose();
  }
  async function submit(event) {
    event.preventDefault();
    if (!valid || busy || latest) return;
    setBusy(true); setError('');
    const body = /^#\s+/.test(content) ? content : '# ' + name.trim() + '\n\n' + content;
    const document = skill ? content : ['---', 'name: ' + slug, 'description: ' + JSON.stringify(description.trim()), '---', '', body].join('\n');
    try {
      const result = await client.saveSkill(path, slug, document, base);
      onSaved(result, slug);
    } catch (cause) {
      const conflict = cause.status === 409 || cause.status === 412;
      setError(conflict ? 'Your draft is still here. Check the current skill in ' + repositoryName + ' before saving again.' : cause.message);
      if (!cause.status || cause.status >= 500 || conflict) {
        try {
          const view = await client.repositoryView(path);
          const saved = view.skills.find((item) => item.name === slug);
          if (saved?.source === 'repository') {
            if (saved.content === document) onSaved(view, slug);
            else if (skill && saved.revision !== base) setLatest(saved);
          }
        } catch { /* The draft remains available if the refresh is offline. */ }
      }
    } finally {
      setBusy(false);
    }
  }
  return <Dialog title={discard ? 'Discard this edit?' : (skill ? 'Edit skill in ' : 'Add skill to ') + repositoryName} onClose={close}>
    {discard ? <>
      <p>Your changes to this skill will be lost.</p>
      <div className="form-actions"><button ref={keepEditing} onClick={resume}>Keep editing</button><button onClick={onClose}>Discard edit</button></div>
    </> : <form onSubmit={submit} className="edit-form">
      <p className="skill-location"><code>{path}</code></p>
      {skill ? <label className="field"><span>{skill.name} / SKILL.md</span>
        <textarea autoFocus ref={editField} aria-label="Skill source" value={content} onChange={(event) => setContent(event.target.value)} spellCheck={false} />
      </label> : <>
        <label className="field">Skill name<input ref={editField} autoFocus required value={name} onChange={(event) => setName(event.target.value)} placeholder="e.g. Review changes" /></label>
        {name && !validName && <p className="error">Use up to 64 lowercase letters, numbers, spaces or single hyphens.</p>}
        <label className="field">Description<input required value={description} onChange={(event) => setDescription(event.target.value)} placeholder="When should the agent use this skill?" /></label>
        <label className="field">Instructions<textarea required value={content} onChange={(event) => setContent(event.target.value)} placeholder="What should the agent do?" /></label>
      </>}
      {error && <p role="alert" className="error">{error}</p>}
      {latest && <section className="skill-conflict">
        <h3>Saved version changed</h3><p>Compare the saved text with your draft above before continuing.</p><pre>{latest.content}</pre>
        <button type="button" onClick={() => { setBase(latest.revision); setLatest(null); setError(''); editField.current?.focus(); }}>Continue with my draft</button>
      </section>}
      <div className="form-actions"><button type="button" onClick={close} disabled={busy}>Cancel</button>
        <button className="primary" disabled={!dirty || !valid || busy || Boolean(latest)}>{busy ? 'Saving…' : 'Save to ' + repositoryName}</button>
      </div>
    </form>}
  </Dialog>;
}
