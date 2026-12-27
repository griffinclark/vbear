import { useEffect, useState } from 'react';
import { BookOpen, ChevronRight, FileText, Pencil, Plus } from 'lucide-react';
import { Dialog } from './Dialog';
import { RepositorySkillEditor } from './RepositorySkillEditor';
import { LaunchCommand } from './LaunchCommand';
import { describeFile, markdownText } from './lib/harness';

function projectName(path) {
  return path.split(/[\\/]/).filter(Boolean).at(-1) || path;
}

function skillTitle(skill) {
  const heading = markdownText(skill.content).trimStart().match(/^#\s+([^\r\n]+)/);
  return heading?.[1].trim() || describeFile('skills/' + skill.name + '/SKILL.md').title;
}

export function RegisterRepository({ path: existingPath, client, onRegistered, onClose }) {
  const [path, setPath] = useState(existingPath || '');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  async function register(event) {
    event.preventDefault();
    if (!path.trim() || busy) return;
    setBusy(true); setError('');
    try { await onRegistered(await client.registerRepository(path.trim())); }
    catch (cause) { setError(cause.message); } finally { setBusy(false); }
  }
  return <Dialog title={existingPath ? 'Use personal harness' : 'Add repository'} onClose={() => !busy && onClose()}>
    <form onSubmit={register}>
      <p>Agents launched with vbear in this checkout will use your primary harness and this repository’s additions.</p>
      <label className="field">Repository path<input autoFocus required readOnly={Boolean(existingPath)} value={path} onChange={(event) => setPath(event.target.value)} placeholder="/path/to/repository" /></label>
      {error && <p className="error" role="alert">{error}</p>}
      <div className="form-actions"><button type="button" disabled={busy} onClick={onClose}>Cancel</button>
        <button className="primary" disabled={busy || !path.trim()}>{busy ? 'Adding…' : 'Use personal harness'}</button></div>
    </form>
  </Dialog>;
}

function SkillList({ skills, empty, onOpen }) {
  if (!skills.length) return <p className="scope-empty">{empty}</p>;
  return <ul className="scope-skills">{skills.map((skill) => {
    const title = skillTitle(skill);
    return <li key={skill.name}><button onClick={() => onOpen(skill)}><FileText size={16} aria-hidden="true" />
      <span>{title}</span><ChevronRight size={15} aria-hidden="true" /></button></li>;
  })}</ul>;
}

export function RepositoryContents({ path, enrolled, client, primary, onRegister, onPrimary }) {
  const [view, setView] = useState(null);
  const [attempt, setAttempt] = useState(0);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [dialog, setDialog] = useState(null);
  const name = projectName(path);
  useEffect(() => {
    let active = true;
    setView(null); setError('');
    if (!primary) return;
    client.repositoryView(path).then((result) => { if (active) setView(result); })
      .catch((cause) => { if (active) setError(cause.message); });
    return () => { active = false; };
  }, [client, path, primary, enrolled, attempt]);
  return <>
    <h2>{name}</h2><p className="project-path">{path}</p>
    {!primary && <p>Choose a primary harness to use in this repository. <button onClick={onPrimary}>Choose primary harness</button></p>}
    {!enrolled && primary && <div className="scope-enroll"><p>This repository currently uses its installed release. Preview your personal skills below.</p><button onClick={() => onRegister(path)}>Use personal harness</button></div>}
    {error ? <p className="error" role="alert">{error} <button onClick={() => setAttempt(attempt + 1)}>Retry</button></p> : !view ? primary && <p role="status">Loading repository skills…</p> : <>
      {notice && <p role="status" className="skill-notice">{notice}</p>}
      <section className="scope-group" aria-labelledby="project-skills-heading">
        <div className="scope-head"><h3 id="project-skills-heading">Only in {name}</h3>
          {enrolled && primary && <button className="primary" onClick={() => setDialog({ edit: true })}><Plus size={15} />Add to {name}</button>}
        </div>
        <SkillList skills={view.skills.filter((item) => item.source === 'repository')} empty="No repository additions yet." onOpen={(skill) => setDialog({ skill })} />
      </section>
      <section className="scope-group" aria-labelledby="primary-skills-heading">
        <div className="scope-head"><h3 id="primary-skills-heading">From my primary harness</h3><button onClick={onPrimary}><BookOpen size={15} />View primary</button></div>
        <SkillList skills={view.skills.filter((item) => item.source === 'primary')} empty="No inherited skills." onOpen={(skill) => setDialog({ skill })} />
      </section>
      {enrolled && primary && <LaunchCommand path={path} />}
    </>}
    {dialog?.edit ? <RepositorySkillEditor path={path} repositoryName={name} client={client} skill={dialog.skill}
      onClose={() => setDialog(null)} onSaved={(result, slug) => { setView(result); setNotice('Saved ' + slug + ' to ' + name + '.'); setDialog(null); }} /> :
      dialog?.skill && <Dialog title={skillTitle(dialog.skill)} onClose={() => setDialog(null)}>
        <p>{dialog.skill.source === 'primary' ? 'From my primary harness' : 'Only in ' + name}</p>
        <pre className="skill-source">{dialog.skill.content}</pre>
        {dialog.skill.source === 'repository' && enrolled && primary && <button onClick={() => setDialog({ edit: true, skill: dialog.skill })}><Pencil size={15} />Edit skill</button>}
      </Dialog>}
  </>;
}
