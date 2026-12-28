import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { Check, CircleAlert, FileBox, X } from 'lucide-react';
import { WorkbenchHeader } from './WorkbenchHeader';
import { WorkbenchFiles } from './WorkbenchFiles';
import { HeaderSlot } from './Pads';
import { LocalProject } from './ProjectLayers';
import { validateWorkbenchFile } from './lib/workbenchFiles';
import './workbench.css';
import { Dialog } from './Dialog';
import { Repositories, RepositoryDialog } from './Repositories';
import { PrimaryHarness, ReleaseChoice } from './PrimaryHarness';
import { RegisterRepository } from './ProjectWorkspace';
import { NotebookReview } from './NotebookReview';
import { useNotebookDraft } from './useNotebookDraft';
import { ReleaseEditor } from './ReleaseEditor';
import { Setup } from './Setup';
import { VersionHistory } from './VersionHistory';
import { exportRelease } from './lib/harness';
import { fileKey, listNames, parseKey } from './lib/layers';
import { addressOf, readPlace } from './lib/places';
import { fileInfo } from './lib/workbenchFiles';
import { AddSkill } from './AddSkill';
import { originHost, RemoveSkill, SkillOrigin, useInstalledSkills } from './SkillOrigin';

function ImportForm({ busy, forPrimary, onClose, onSubmit }) {
  const [file, setFile] = useState(null);
  const [error, setError] = useState('');
  const [reading, setReading] = useState(false);
  const pending = busy || reading;
  async function submit(event) {
    event.preventDefault();
    if (pending || !file) return;
    setReading(true);
    setError('');
    try {
      await onSubmit(file);
    } catch (cause) {
      setError(cause.message);
    } finally {
      setReading(false);
    }
  }
  return (
    <Dialog title="Import a release" onClose={() => !pending && onClose()}>
      <form onSubmit={submit}>
        <p>Choose a file that vbear exported.</p>
        <label className="file-drop">
          <FileBox size={30} />
          <span>{file?.name || 'Choose release file'}</span>
          <small>.json</small>
          <input
            type="file"
            aria-label="Release file"
            disabled={pending}
            accept=".json"
            onChange={(event) => {
              setError('');
              setFile(event.target.files[0] ?? null);
            }}
          />
        </label>
        {error && (
          <p className="error" role="alert">
            {error}
          </p>
        )}
        <div className="form-actions">
          <button type="button" disabled={pending} onClick={onClose}>
            Cancel
          </button>
          <button className="primary" disabled={!file || pending}>
            {pending ? 'Importing…' : forPrimary ? 'Import and use as primary' : 'Import release'}
          </button>
        </div>
      </form>
    </Dialog>
  );
}

export function Workspace({ client }) {
  const [location, setLocation] = useState(readPlace);
  const [index, setIndex] = useState(null);
  const [loaded, setLoaded] = useState(null);
  const [repoDrafts, setRepoDrafts] = useState(new Map());
  const [fault, setFault] = useState('');
  const [notice, setNotice] = useState('');
  const [dialog, setDialog] = useState(null);
  const [busy, setBusy] = useState(false);
  const [reviewing, setReviewing] = useState(false);
  const [retry, setRetry] = useState(0);
  const [toolSlot, setToolSlot] = useState(null);
  const [skippedSetup, setSkippedSetup] = useState(false);
  // A skill being added, changed or moved: undefined until this program has said
  // whether it can do that, then null or what AddSkill needs to start.
  const [skill, setSkill] = useState(client.skills ? undefined : null);
  const [canAddSkills, setCanAddSkills] = useState(false);
  const [skillSaving, setSkillSaving] = useState(false);
  const [skillChanges, setSkillChanges] = useState(0);
  const sequence = useRef(0);
  const active = useRef(false);
  // How many steps this page has added to the browser's history.
  const steps = useRef(window.history.state?.at ?? 0);
  const leaving = useRef(false);
  const latest = useRef({});
  const refresh = useCallback(async () => {
    const request = ++sequence.current;
    const next = await client.index();
    if (active.current && request === sequence.current) setIndex(next);
    return next;
  }, [client]);
  useEffect(() => {
    active.current = true;
    refresh().catch((cause) => {
      if (active.current) setFault(cause.message);
    });
    return () => {
      active.current = false;
      sequence.current++;
    };
  }, [refresh, retry]);
  useEffect(() => {
    if (!client.skills) return;
    let live = true;
    client.skills.pending().then(
      (review) => {
        if (!live) return;
        setCanAddSkills(review !== undefined);
        setSkill(review ? { request: { review }, command: true } : null);
        if (review) setLocation((old) => ({ ...old, scope: 'skill' }));
      },
      (cause) => {
        if (!live) return;
        setSkill(null);
        setFault(cause.message);
      },
    );
    return () => {
      live = false;
    };
  }, [client]);
  const waiting = Boolean(skill?.command) && !skill.ended;
  useEffect(() => {
    window.history.replaceState({ at: steps.current }, '');
    function travel({ state }) {
      const { place, draft: open, held } = latest.current;
      const from = steps.current;
      // An address that someone typed is a step of its own.
      const to = state?.at ?? from + 1;
      if (!state) window.history.replaceState({ at: to }, '');
      if (to === from) return;
      // The answer to a save belongs on the page that asked for it.
      if (held && !leaving.current) return window.history.go(from - to);
      leaving.current = false;
      steps.current = to;
      const next = readPlace();
      if (addressOf(next) !== addressOf(place)) {
        show(next);
        setSkill((old) => (old === undefined || old?.command ? old : null));
      }
      setReviewing(Boolean(state?.review && open));
    }
    window.addEventListener('popstate', travel);
    return () => window.removeEventListener('popstate', travel);
  }, []);
  useEffect(() => {
    // The command in the terminal ends when this page does.
    if (!waiting) return;
    window.addEventListener('pagehide', client.skills.leave);
    return () => window.removeEventListener('pagehide', client.skills.leave);
  }, [client, waiting]);
  const installed = useInstalledSkills(client, index);
  const describePrimary = useCallback(
    (file) => ({ ...fileInfo(file), origin: originHost(installed, 'primary', file.path) }),
    [installed],
  );
  const repositories = index?.repositories?.map((r) => ({
    ...r,
    id: r.path,
    name: r.path.split(/[\\/]/).filter(Boolean).at(-1) || r.path,
  })) ?? [];
  const row = repositories.find((r) => r.id === location.repository);
  const personal = typeof index?.primary === 'string';
  // Setup starts from no harness at all, or adds an agent to the primary one.
  const empty = personal && !index.primary && !index.releases.length;
  const canSetUp = personal && (empty || Boolean(index.primary));
  const setup = location.scope === 'setup' && canSetUp;
  const primary = location.scope === 'primary' || (location.scope === 'setup' && !setup);
  const fileScope = primary || location.scope === 'edition';
  const activeDigest =
    (fileScope && (primary && personal ? index.primary : location.digest || index?.current)) || '';
  const primaryRelease = index?.releases?.find((item) => item.digest === index.primary);
  const release = loaded?.digest === activeDigest ? loaded.release : null;
  const readError = loaded?.digest === activeDigest ? loaded.error : '';
  const notebook = useNotebookDraft({ client, refresh, onPublished: finishNotebook });
  const draft = notebook.draft;
  latest.current = { place: location, draft, held: busy || notebook.busy || skillSaving || waiting };
  useEffect(() => {
    if (!draft) setReviewing(false);
  }, [draft]);
  const here =
    draft &&
    fileScope &&
    (draft.base === activeDigest || draft.originBase === activeDigest);
  const historic =
    location.scope === 'edition' && Boolean(location.digest) && location.digest !== index?.current;
  // A draft can move onto the latest base during reconciliation. Keep that exact
  // source visible after the move, even if the personal selection is still older.
  const readOnly = historic && !here
    ? 'This earlier version is read-only.'
    : draft && !here
      ? 'Review your open draft before starting another harness edit.'
      : undefined;
  useEffect(() => {
    let live = true;
    if (!activeDigest) return;
    client
      .read(activeDigest)
      .then((r) => {
        if (live) setLoaded({ digest: activeDigest, release: r });
      })
      .catch((cause) => {
        if (live) setLoaded({ digest: activeDigest, error: cause.message });
      });
    return () => {
      live = false;
    };
  }, [client, activeDigest, retry]);
  useEffect(() => {
    function warn(event) {
      event.preventDefault();
      event.returnValue = '';
    }
    if (repoDrafts.size) window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [repoDrafts.size]);
  // A skill that a command sent for review comes first.
  const newHere = primary && empty && skill === null && !skippedSetup;
  useLayoutEffect(() => {
    if (newHere) go('setup', {}, { replace: true });
  }, [newHere]);
  /** Puts a place in the address bar, one step further than the last one. */
  function visit(place, { replace = false } = {}) {
    const same = addressOf(readPlace()) === addressOf(place);
    // A review has the address of its file, so leaving it takes its step back.
    const reviewed = window.history.state?.review;
    if (reviewed && same) {
      leaving.current = true;
      window.history.back();
    } else if (reviewed || same || replace) window.history.replaceState({ at: steps.current }, '', addressOf(place));
    else window.history.pushState({ at: ++steps.current }, '', addressOf(place));
  }
  function show(place) {
    setLocation(place);
    setFault('');
    setNotice('');
    setDialog(null);
  }
  function go(scope, { repository = '', digest = '', file = '' } = {}, options) {
    const place = { scope, repository, digest, file };
    visit(place, options);
    show(place);
    setReviewing(false);
  }
  function openSkill(request) {
    const from = location;
    go('skill');
    setSkill({ request: { ...request, checkout: from.repository }, from });
  }
  function closeSkill(reason) {
    if (skill?.command) {
      // The program can be gone already, and then there is nothing left to end.
      client.skills.close(reason).catch(() => {});
      setSkill({ ...skill, ended: true });
      return;
    }
    setSkill(null);
    if (!skill?.from) return go('primary', {}, { replace: true });
    show(skill.from);
    window.history.back();
  }
  function skillSaved(saved) {
    setSkill((old) => ({ ...old, saved }));
    setSkillChanges((n) => n + 1);
    // Adding to the primary harness selects a new release.
    refresh().catch(() => {});
  }
  function seeSkill({ change, open }) {
    const file = 'skills/' + change.name + '/SKILL.md';
    setSkill(null);
    if (open.place === 'primary') return go('primary', { file }, { replace: true });
    const layer = open.place.startsWith('shared/') ? open.place : 'project';
    go('repository', { repository: open.path, file: fileKey(layer, file) }, { replace: true });
  }
  function skillAction({ type, skill: chosen, copies }) {
    if (type === 'update') openSkill({ replacing: chosen.name });
    else if (type === 'move') openSkill({ name: chosen.name, place: chosen.place });
    else setDialog({ type: 'remove-skill', skill: chosen, copies });
  }
  async function skillRemoved({ change, undo }) {
    setSkillChanges((n) => n + 1);
    go(location.scope, { repository: location.repository }, { replace: true });
    setFault(change.warnings.join(' '));
    setNotice({
      text: 'Removed ' + change.name + ' from ' + listNames(change.saved.map((item) => item.title)) + '.',
      undo: undo && (() => undoRemoval(undo, change.name)),
    });
    await refresh().catch((cause) => setFault(cause.message));
  }
  async function undoRemoval(id, name) {
    setBusy(true);
    try {
      await client.skills.undo(id);
      setSkillChanges((n) => n + 1);
      setNotice(name + ' is back.');
      await refresh();
    } catch (cause) {
      setNotice('');
      setFault(cause.message);
    } finally {
      setBusy(false);
    }
  }
  function selectFile(path, options) {
    visit({ ...location, file: path }, options);
    setLocation((old) => (old.file === path ? old : { ...old, file: path }));
  }
  function editRepository(id, path, entry) {
    setRepoDrafts((old) => {
      const next = new Map(old),
        files = new Map(next.get(id));
      if (entry) files.set(path, entry);
      else files.delete(path);
      if (files.size) next.set(id, files);
      else next.delete(id);
      return next;
    });
  }
  function reload() {
    setFault('');
    setRetry((n) => n + 1);
  }
  async function selectPrimary(base, digest, version) {
    setBusy(true);
    setFault('');
    try {
      let warning = '';
      try {
        await client.selectPrimary(base, digest);
      } catch (cause) {
        const observed = await refresh();
        if (observed.primary !== digest) {
          if ([409, 412].includes(cause.status))
            throw new Error(
              'Your primary changed while this page was open. Review the current selection before saving again.',
            );
          throw cause;
        }
        // The choice was saved, but Claude Code or Codex could not load it.
        if (cause.status === 502) warning = cause.message;
      }
      const observed = await refresh();
      go('primary', { file: location.file });
      setFault(warning);
      setNotice(
        observed.primary === digest
          ? (version ? 'Version ' + version + ' published as' : 'Changed') + ' your primary harness.'
          : 'Your primary changed again. Showing the latest selection.',
      );
    } finally {
      setBusy(false);
    }
  }
  async function finishNotebook(digest, version, adoption) {
    const file = location.file;
    try {
      if (adoption) {
        await selectPrimary(adoption.primaryBase, digest, version);
      } else {
        await refresh();
        go('edition', { digest, file });
        setNotice('Version ' + version + ' published.');
      }
    } catch (cause) {
      go('edition', { digest, file });
      setFault(
        'Version ' +
          version +
          ' was published. ' +
          (adoption ? 'Review your primary selection. ' : 'Refresh to reopen the release. ') +
          cause.message,
      );
    } finally {
      setReviewing(false);
      // The review and the button that opened it are both gone.
      requestAnimationFrame(() => document.getElementById('main-content')?.focus({ preventScroll: true }));
    }
  }
  function publishDraft(version, adopt) {
    for (const [path, content] of draft.changes) {
      const issue = validateWorkbenchFile(
        path,
        content,
        draft.release.files.find((f) => f.path === path)?.content,
      );
      if (issue) throw new Error(path + ': ' + issue);
    }
    return notebook.publish(version, adopt);
  }
  function start(type, forPrimary = primary && personal) {
    setDialog({
      type,
      forPrimary,
      base: index?.current || '',
    });
  }
  async function saveRelease(operation) {
    const { forPrimary } = dialog;
    setBusy(true);
    try {
      const { digest } = await operation();
      if (!digest) throw new Error('The release receipt is missing. Check version history.');
      if (setup) setDialog(null);
      else go(forPrimary ? 'primary' : 'edition', { digest });
      setNotice('Release published.');
      try {
        const observed = await refresh();
        if (forPrimary && observed.primary === digest) {
          setNotice('Your primary harness was saved.');
        } else if (forPrimary) {
          setFault('The release was published. Review the current primary selection.');
        }
      } catch (cause) {
        setIndex(null);
        setFault('The release was published. Refresh to reopen the saved selection. ' + cause.message);
      }
    } catch (cause) {
      if ([409, 412].includes(cause.status)) await refresh().catch(() => {});
      throw cause;
    } finally {
      setBusy(false);
    }
  }
  async function publish(file) {
    if (!file) throw new Error('Choose a file that vbear exported.');
    let data;
    try {
      data = JSON.parse(await file.text());
    } catch {
      throw new Error('The file is not valid JSON. Choose a vbear release export.');
    }
    if (typeof data?.name !== 'string' || typeof data?.version !== 'string' || !data.files?.length)
      throw new Error('A vbear release needs a name, version and files.');
    return saveRelease(() => client.publish(dialog.base, data));
  }
  function create({ name, content }) {
    const data = {
      name,
      version: '1.0.0',
      source: 'Created in vbear',
      files: [
        { path: 'AGENTS.md', content: content.endsWith('\n') ? content : content + '\n' },
        {
          path: 'lifecycle.md',
          content:
            '# Development lifecycle\n\nFollow the [agent instructions](AGENTS.md) in this repository.\n',
        },
      ],
    };
    return saveRelease(() => client.publish(dialog.base, data));
  }
  async function repositoryAction(action, path, digest) {
    setBusy(true);
    try {
      await client.repo(action, path, digest);
      go('installations');
      setNotice(
        {
          install: 'Installed harness',
          verify: 'Verified installed harness',
          rollback: 'Rolled back installation',
        }[action] +
          ' in ' +
          path +
          '.',
      );
      await refresh().catch((cause) =>
        setFault('The change was saved. Refresh to reload installations. ' + cause.message),
      );
    } finally {
      setBusy(false);
    }
  }
  const isBusy = busy || notebook.busy;
  const openPrimary = (file) =>
    go('primary', { file: typeof file === 'string' ? file : primary ? location.file : '' });
  function openReview() {
    // The review covers the draft's own files, so show those beside it.
    if (!here) {
      if (personal && draft.originBase === index.primary) go('primary');
      else go('edition', { digest: draft.base });
    }
    window.history.pushState({ at: ++steps.current, review: true }, '');
    setReviewing(true);
  }
  function closeReview() {
    setReviewing(false);
    if (window.history.state?.review) visit(location);
  }
  const onRepository = (id) =>
    go('repository', { repository: id, file: location.repository === id ? location.file : '' });
  // The file someone is reading, by its name in a version of the harness.
  function readingFile() {
    if (location.scope !== 'repository') return location.file;
    const { layer, path } = parseKey(location.file);
    return ['', 'release'].includes(layer) ? path : '';
  }
  async function viewVersion(digest, file = location.file) {
    const found = file && (await client.read(digest).catch(() => null));
    // Someone can go elsewhere before the answer comes.
    if (latest.current.place !== location) return;
    const place = { file: found && !found.files.some((item) => item.path === file) ? 'AGENTS.md' : file };
    if (digest === index.primary) go('primary', place);
    else go('edition', { ...place, digest });
  }
  /** Points a project whose folder is gone at its new folder, or takes it off the list. */
  async function settleProject({ id, name }, folder) {
    setBusy(true);
    try {
      let moved, warning;
      try {
        if (folder) moved = await client.moveMissing(id, folder);
        else await client.removeMissing(id);
      } catch (cause) {
        // The list was saved, but Claude Code or Codex could not load it.
        if (cause.status !== 502) throw cause;
        warning = cause.message;
      }
      setRepoDrafts((old) => {
        const next = new Map(old);
        const edits = next.get(id);
        next.delete(id);
        if (moved && edits) next.set(moved.path, new Map([...edits, ...(next.get(moved.path) || [])]));
        return next;
      });
      setIndex((old) => {
        const others = old.repositories.filter((item) => item.path !== id);
        const listed = !moved || others.some((item) => item.path === moved.path);
        return {
          ...old,
          repositories: listed ? others : old.repositories.map((item) => (item.path === id ? moved : item)),
        };
      });
      if (moved) go('repository', { repository: moved.path, file: location.file }, { replace: true });
      else go('primary', {}, { replace: true });
      if (warning) setFault(warning);
      else if (!moved) setNotice('Removed ' + name + ' from the list.');
      await refresh().catch((cause) => setFault('The list was saved. Refresh to reload it. ' + cause.message));
    } finally {
      setBusy(false);
    }
  }
  async function registered(r) {
    await refresh();
    onRepository(r.path);
  }
  const options = (close) => {
    const item = (label, action) => (
      <button
        onClick={() => {
          close();
          action();
        }}
      >
        {label}
      </button>
    );
    return (
      <>
        {item('Version history', () => go('history', { file: readingFile() }))}
        {canSetUp && item('Set up an agent', () => go('setup'))}
        {personal &&
          Boolean(index?.primary || index?.releases.length) &&
          item('Change primary release', () => setDialog({ type: 'choice' }))}
        {canAddSkills && item('Add a skill', () => openSkill())}
        {index && item('Import release', () => start('import', false))}
        {release && item('Export release', () => exportRelease(release))}
        {release &&
          item('Use in my repository', () => setDialog({ type: 'install', release, digest: activeDigest }))}
        {item('Installed releases', () => go('installations'))}
      </>
    );
  };
  const showsFiles =
    Boolean(index) &&
    skill !== undefined &&
    (location.scope === 'repository' ? Boolean(row) : fileScope && Boolean(activeDigest));
  useEffect(() => {
    // Someone may still want to undo, so that message waits for them.
    if (!notice || notice.undo || !showsFiles) return;
    const timer = setTimeout(() => setNotice(''), 8000);
    return () => clearTimeout(timer);
  }, [notice, showsFiles]);
  const review = Boolean(reviewing && draft && fileScope);
  const showsVersions = Boolean(index?.releases.length) && location.scope === 'history';
  return (
    <HeaderSlot.Provider value={toolSlot}>
      <div className={'workbench' + (showsFiles || showsVersions ? ' workbench-fixed' : '')}>
        <a
          href="#main-content"
          className="skip-link"
          onClick={(event) => {
            // The address already says which project is open.
            event.preventDefault();
            document.getElementById('main-content').focus();
          }}
        >
          Skip to editor
        </a>
        {setup ? (
          <Setup
            client={client}
            primary={primaryRelease}
            onChanged={refresh}
            onImport={() => start('import', true)}
            onClose={() => {
              setSkippedSetup(true);
              go('primary', {}, { replace: true });
            }}
          />
        ) : (
          <>
            <WorkbenchHeader
              scope={location.scope}
              repositories={repositories}
              repository={row}
              disabled={isBusy}
              onPrimary={openPrimary}
              onRepository={onRepository}
              onAddRepository={index ? () => setDialog({ type: 'add' }) : undefined}
              options={options}
              toolsRef={setToolSlot}
              title={
                skill?.request?.place ? 'Change where a skill applies' : skill?.request?.replacing ? 'Update a skill' : 'Add a skill'
              }
              closing={!skillSaving}
              onClose={skill?.ended ? undefined : () => closeSkill(skill?.saved ? 'done' : 'cancel')}
            >
              {fileScope && draft && !review && (
                <button className="wb-key wb-go" disabled={isBusy} onClick={openReview}>
                  Review {draft.changes.size} edited {draft.changes.size === 1 ? 'file' : 'files'}
                </button>
              )}
              {/* Beside the pads, a banner would push them down. */}
              {showsFiles && (
                <span className="wb-said" role="status">
                  {notice.text || notice}
                </span>
              )}
              {showsFiles && notice.undo && (
                <button type="button" className="wb-key" disabled={isBusy} onClick={notice.undo}>
                  Undo
                </button>
              )}
            </WorkbenchHeader>
            <main id="main-content" tabIndex={-1}>
              {(fault || readError) && (
                <div className="message problem" role="alert">
                  <CircleAlert size={17} />
                  <span>{fault || readError}</span>
                  <button onClick={reload}>Refresh</button>
                </div>
              )}
              {notice && !showsFiles && (
                <div className="message" role="status">
                  <Check size={17} />
                  <span>{notice.text || notice}</span>
                  {notice.undo && (
                    <button disabled={isBusy} onClick={notice.undo}>
                      Undo
                    </button>
                  )}
                  <button className="icon-only" aria-label="Dismiss message" onClick={() => setNotice('')}>
                    <X size={15} />
                  </button>
                </div>
              )}
              {((!index && !fault && location.scope !== 'skill') || (skill === undefined && !fault)) && (
                <p className="bench-empty" role="status">
                  Opening harness…
                </p>
              )}
              {location.scope === 'skill' &&
                skill !== undefined &&
                (skill?.ended ? (
                  <section className="skill-upload">
                    <h2>{skill.saved ? 'All done' : 'Nothing was added'}</h2>
                    <p>You can close this page and go back to your terminal or chat.</p>
                  </section>
                ) : (
                  <AddSkill
                    client={client}
                    request={skill?.request}
                    command={skill?.command}
                    onSaving={setSkillSaving}
                    onSaved={skillSaved}
                    onUndone={() => skillSaved(null)}
                    onSee={seeSkill}
                    onClose={closeSkill}
                  />
                ))}
              {index &&
                skill !== undefined &&
                fileScope &&
                (primary && personal && !index.primary ? (
                  <div className="bench-body">
                    <PrimaryHarness
                      index={index}
                      busy={isBusy}
                      onCreate={() => start('create')}
                      onImport={() => start('import')}
                      onChoose={() => setDialog({ type: 'choice' })}
                    />
                  </div>
                ) : activeDigest ? (
                  <>
                    {location.scope === 'edition' && (
                      <div className="edition-caption">
                        <span>
                          {release?.name} {release?.version}
                        </span>
                        <button disabled={isBusy} onClick={openPrimary}>
                          Back to primary
                        </button>
                      </div>
                    )}
                    <div className={'wb-desk' + (review ? ' wb-desk-review' : '')}>
                      {release ? (
                        <WorkbenchFiles
                          key={activeDigest}
                          release={here ? draft.release : release}
                          editable={!readOnly && !isBusy}
                          readOnlyNote={readOnly}
                          changes={here ? draft.changes : undefined}
                          initialPath={location.file}
                          onSelectFile={selectFile}
                          reviewing={review ? draft.changes : undefined}
                          onLeaveReview={() => setReviewing(false)}
                          busy={notebook.busy}
                          describeFile={activeDigest === index.primary ? describePrimary : undefined}
                          banner={
                            activeDigest === index.primary
                              ? (path) => (
                                  <SkillOrigin skills={installed} place="primary" path={path} disabled={isBusy} onAction={skillAction} />
                                )
                              : undefined
                          }
                          onChange={(path, text) => {
                            selectFile(path, { replace: true });
                            notebook.edit(
                              here ? draft.base : activeDigest,
                              here ? draft.release : release,
                              path,
                              text,
                              index.current,
                              index.primary,
                            );
                          }}
                        />
                      ) : (
                        !readError && (
                          <p className="bench-empty" role="status">
                            Loading harness files…
                          </p>
                        )
                      )}
                      {review && (
                        <NotebookReview
                          release={draft.release}
                          changes={draft.changes}
                          primaryVersion={primaryRelease?.version}
                          currentEdition={
                            draft.base !== draft.publicationBase
                              ? index?.releases.find((r) => r.digest === draft.publicationBase)
                              : undefined
                          }
                          allowAdopt={personal && draft.primaryBase !== undefined}
                          busy={notebook.busy}
                          stale={draft.publicationBase !== index?.current}
                          conflicts={notebook.conflicts}
                          onClose={closeReview}
                          onPublish={publishDraft}
                          onDiscard={() => {
                            notebook.discard();
                            closeReview();
                          }}
                          onReconcile={notebook.reconcile}
                          onResolve={notebook.resolve}
                        />
                      )}
                    </div>
                  </>
                ) : (
                  <div className="bench-body">
                    <h2>Create your first harness</h2>
                    <button className="primary" onClick={() => start('create')}>
                      Create a harness
                    </button>{' '}
                    <button onClick={() => start('import')}>Import release</button>
                  </div>
                ))}
              {index &&
                location.scope === 'repository' &&
                (row ? (
                  <LocalProject
                    key={row.id + ':' + skillChanges}
                    row={row}
                    client={client}
                    index={index}
                    drafts={repoDrafts.get(row.id)}
                    onDraft={editRepository}
                    onBusy={setBusy}
                    onPrimary={openPrimary}
                    onRegister={(path) => setDialog({ type: 'register', path })}
                    onSkill={skillAction}
                    initialPath={location.file}
                    onSelectFile={selectFile}
                    onNotice={setNotice}
                    onSettle={settleProject}
                  />
                ) : (
                  <div className="bench-body">Repository unavailable. Choose another scope.</div>
                ))}
              {index && location.scope === 'history' && (
                <VersionHistory
                  client={client}
                  index={index}
                  digest={location.digest}
                  onChoose={(digest, options) => go('history', { digest, file: location.file }, options)}
                  onView={viewVersion}
                />
              )}
              {index && location.scope === 'installations' && (
                <section className="bench-body">
                  <Repositories
                    index={index}
                    current={index.releases.find((r) => r.digest === index.current)}
                    onLibrary={openPrimary}
                    onAction={repositoryAction}
                    busy={isBusy}
                  />
                </section>
              )}
            </main>
          </>
        )}
        {dialog?.type === 'choice' && (
          <ReleaseChoice
            index={index}
            primary={primaryRelease}
            busy={busy}
            onSelect={selectPrimary}
            onClose={() => setDialog(null)}
          />
        )}
        {dialog?.type === 'import' && (
          <ImportForm
            busy={busy}
            forPrimary={dialog.forPrimary}
            onClose={() => setDialog(null)}
            onSubmit={publish}
          />
        )}
        {dialog?.type === 'create' && (
          <ReleaseEditor
            busy={busy}
            forPrimary={dialog.forPrimary}
            onClose={() => setDialog(null)}
            onPublish={create}
          />
        )}
        {dialog?.type === 'install' && (
          <RepositoryDialog
            action="install"
            release={dialog.release}
            digest={dialog.digest}
            busy={busy}
            onAction={repositoryAction}
            onClose={() => setDialog(null)}
          />
        )}
        {dialog?.type === 'remove-skill' && (
          <RemoveSkill
            client={client}
            skill={dialog.skill}
            copies={dialog.copies}
            onClose={() => setDialog(null)}
            onRemoved={skillRemoved}
          />
        )}
        {['add', 'register'].includes(dialog?.type) && (
          <RegisterRepository
            path={dialog.path || ''}
            client={client}
            onClose={() => setDialog(null)}
            onRegistered={registered}
          />
        )}
      </div>
    </HeaderSlot.Provider>
  );
}
