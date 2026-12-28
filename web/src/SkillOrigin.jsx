import { useEffect, useRef, useState } from 'react';
import { Dialog } from './Dialog';
import { listNames, projectNames } from './lib/layers';
import { hostOf } from './lib/skills';
import './add-skill.css';

const none = [];

/** The skills on this computer that came from a file, read again when `trigger` changes. */
export function useInstalledSkills(client, trigger) {
  const [skills, setSkills] = useState(none);
  useEffect(() => {
    if (!client.skills || !trigger) return;
    let active = true;
    // The rest of the page works without this list, so a failure only hides it.
    client.skills.list().then(
      (found) => active && setSkills(found),
      () => active && setSkills(none),
    );
    return () => {
      active = false;
    };
  }, [client, trigger]);
  return skills;
}

const copyAt = (skills, place, path) => skills.find((skill) => skill.place === place && path === 'skills/' + skill.name + '/SKILL.md');

/** The website that the skill at this path came from, for lists of files. */
export function originHost(skills, place, path) {
  const skill = copyAt(skills, place, path);
  return skill ? hostOf(skill.source) || 'a file' : '';
}

/** Says where a skill came from, with what someone can do about it. */
export function SkillOrigin({ skills, place, path, disabled, onAction }) {
  const skill = copyAt(skills, place, path);
  if (!skill) return null;
  const copies = skills.filter((other) => other.name === skill.name);
  const host = hostOf(skill.source);
  const act = (type) => () => onAction({ type, skill, copies });
  return (
    <div className="skill-origin" role="group" aria-label={'Where ' + skill.name + ' came from'}>
      <span>
        From{' '}
        {host ? (
          <a href={skill.source} target="_blank" rel="noopener noreferrer">
            {skill.source.replace(/^https?:\/\//, '').replace(/\/$/, '')}
          </a>
        ) : (
          'a file'
        )}
        {skill.version && ', version ' + skill.version}
        {skill.edited.length > 0 && ', with your edits'}
        <small>In {listNames(copies.map((copy) => copy.title))}</small>
      </span>
      <button type="button" disabled={disabled} onClick={act('update')}>
        Update from a file
      </button>
      <button type="button" disabled={disabled} onClick={act('move')}>
        Change where it applies
      </button>
      <button type="button" disabled={disabled} onClick={act('remove')}>
        Remove
      </button>
    </div>
  );
}

export function RemoveSkill({ client, skill, copies, onClose, onRemoved }) {
  const [chosen, setChosen] = useState(() => new Set([skill.place]));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const locked = useRef(false);
  const going = copies.filter((copy) => chosen.has(copy.place));
  const every = going.some((copy) => copy.place === 'primary');
  const names = projectNames([...new Set(going.flatMap((copy) => (copy.place === 'primary' ? [] : copy.projects)))].sort());
  // Another subharness that is on in the same project can have it too.
  const kept = copies.find(
    (copy) => !chosen.has(copy.place) && going.some((gone) => gone.place !== 'primary' && copy.projects.some((id) => gone.projects.includes(id))),
  );
  const still = kept && projectNames(kept.projects.filter((id) => going.some((gone) => gone.projects.includes(id))));
  async function remove(event) {
    event.preventDefault();
    if (locked.current || !going.length) return;
    locked.current = true;
    setBusy(true);
    setError('');
    try {
      onRemoved(
        await client.skills.remove(
          skill.name,
          going.map(({ place, digest, projects }) => ({ place, digest, projects })),
        ),
      );
    } catch (cause) {
      setError(cause.message + (cause.status === 409 ? '. Close this and open the skill again.' : ''));
      locked.current = false;
      setBusy(false);
    }
  }
  return (
    <Dialog title={'Remove ' + skill.name + '?'} onClose={() => !locked.current && onClose()}>
      <form onSubmit={remove}>
        {copies.length > 1 && (
          <fieldset className="remove-places">
            <legend>Remove it from</legend>
            {copies.map((copy) => (
              <label className="skill-option" key={copy.place}>
                <input
                  type="checkbox"
                  checked={chosen.has(copy.place)}
                  disabled={busy}
                  onChange={(event) => {
                    const next = new Set(chosen);
                    if (event.target.checked) next.add(copy.place);
                    else next.delete(copy.place);
                    setChosen(next);
                  }}
                />
                <b>{copy.title}</b>
              </label>
            ))}
          </fieldset>
        )}
        <p>
          {!going.length
            ? 'Choose at least one place.'
            : every
              ? 'New chats in every project stop getting it.'
              : names.length
                ? 'New chats in ' + listNames(names) + ' stop getting it from ' + listNames(going.map((copy) => copy.title)) + '.'
                : 'No project uses ' + listNames(going.map((copy) => copy.title)) + ' now.'}
          {still && ' ' + listNames(still) + (still.length > 1 ? ' still get' : ' still gets') + ' it from ' + kept.title + '.'}
          {going.some((copy) => copy.edited.length) && ' Your edits go with it.'}
        </p>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <div className="form-actions">
          <button type="button" disabled={busy} onClick={onClose}>
            Cancel
          </button>
          <button className="primary" disabled={busy || !going.length}>
            {busy ? 'Removing…' : 'Remove'}
          </button>
        </div>
      </form>
    </Dialog>
  );
}
