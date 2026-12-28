import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ChevronDown, ChevronRight, Plus, Search } from 'lucide-react';
import { Dialog } from './Dialog';
import { FileDiff } from './NotebookReview';
import { RepositoryWorkbench } from './RepositoryWorkbench';
import { FileSelector, NewFile, WorkbenchFiles } from './WorkbenchFiles';
import { originHost, SkillOrigin, useInstalledSkills } from './SkillOrigin';
import { Switch } from './ui';
import {
  fileKey,
  isShared,
  itemName,
  layeredDraft,
  layerFileInfo,
  layerPlace,
  listNames,
  parseKey,
  plainDraft,
  projectNames,
} from './lib/layers';
import { isSkillSource } from './lib/skills';
import { validateWorkbenchFile } from './lib/workbenchFiles';
import './project-layers.css';

const noDrafts = new Map();
const flatLimit = 14;
const emptyCheckout = { id: 'checkout', title: 'Files in this checkout', on: true, files: [] };
const isLayered = (view) => Boolean(view?.repository && view.layers.length);

/** A project on this computer. Older vbear apps have no layers to show. */
export function LocalProject(props) {
  const { client, row, index, drafts = noDrafts, onDraft } = props;
  const [state, setState] = useState({});
  const [attempt, setAttempt] = useState(0);
  const readings = useRef(0);
  const supported = Boolean(client.projectLayers) && (row.mode !== 'personal' || Boolean(index.primary));
  useEffect(() => {
    if (!supported) return;
    let active = true;
    // The page for a checkout with no remote stays up while this looks again.
    setState((old) => (old.ready && !isLayered(old.view) ? old : {}));
    client.projectLayers(row.id).then(
      (view) => active && setState({ view, ready: true, reading: ++readings.current }),
      (cause) =>
        active &&
        setState((old) => ({ ...(old.ready && !isLayered(old.view) ? old : {}), error: cause.message })),
    );
    return () => {
      active = false;
    };
  }, [client, row.id, row.mode, supported, attempt, index.primary]);
  // Each edit to a file kept in the checkout is stored once, under the key of
  // the page that made it last.
  const [plain, layered] = useMemo(() => {
    const items = [...drafts];
    return [
      new Map(
        items
          .filter(([, item]) => !item.layer || item.layer === 'checkout')
          .map(([key, item]) => (item.layer ? [item.path, plainDraft(item)] : [key, item])),
      ),
      new Map(items.map(([key, item]) => (item.layer ? [key, item] : [fileKey('checkout', key), layeredDraft(key, item)]))),
    ];
  }, [drafts]);
  const setPlainDraft = (id, path, item) => {
    onDraft(id, fileKey('checkout', path), null);
    onDraft(id, path, item);
  };
  const setLayeredDraft = (id, key, item) => {
    const { layer, path } = parseKey(key);
    if (layer === 'checkout') onDraft(id, path, null);
    onDraft(id, key, item);
  };
  const wanted = parseKey(props.initialPath || '');
  const unlayered = useCallback((view) => setState({ view, ready: true }), []);
  if (!supported || (state.ready && !isLayered(state.view)))
    return (
      <RepositoryWorkbench
        {...props}
        drafts={plain}
        onDraft={setPlainDraft}
        initialPath={['', 'checkout', 'release'].includes(wanted.layer) ? wanted.path : ''}
        onRefresh={() => setAttempt((n) => n + 1)}
        hint={
          supported &&
          [
            state.error,
            state.view && 'To use subharnesses here, add a Git remote named origin to this checkout, then refresh.',
            state.view && layered.size > plain.size && 'Your unsaved edits are kept until then.',
          ]
            .filter(Boolean)
            .join(' ')
        }
      />
    );
  if (!state.ready)
    return (
      <div className="bench-empty">
        {state.error ? (
          <p role="alert">
            {state.error} <button onClick={() => setAttempt((n) => n + 1)}>Retry</button>
          </p>
        ) : (
          <p role="status">Opening project…</p>
        )}
      </div>
    );
  return (
    <ProjectLayers
      key={state.reading}
      {...props}
      drafts={layered}
      onDraft={setLayeredDraft}
      initialView={state.view}
      onUnlayered={unlayered}
    />
  );
}

function firstFile(layers) {
  for (const layer of layers) {
    if (!layer.on || !layer.files.length) continue;
    const main = ['project.md', 'rules.md', 'AGENTS.md'].find((path) => layer.files.some((f) => f.path === path));
    return { layer: layer.id, path: main || layer.files[0].path };
  }
  return { layer: layers[0].id, path: '' };
}

function startingFile(layers, key) {
  const wanted = parseKey(key || '');
  if (!wanted.path) return firstFile(layers);
  const layer = layers.find((item) =>
    wanted.layer ? item.id === wanted.layer : item.on && item.files.some((f) => f.path === wanted.path),
  );
  return layer ? { layer: layer.id, path: wanted.path } : firstFile(layers);
}

function LayerFiles({ layer, entries, changes, selected, searching, onSelect }) {
  const [groups, setGroups] = useState(() => new Set(['Instructions']));
  const [packages, setPackages] = useState(() => new Set());
  const toggle = (set) => (key) =>
    set((old) => {
      const next = new Set(old);
      if (!next.delete(key)) next.add(key);
      return next;
    });
  const current = entries.find((file) => file.path === selected);
  useEffect(() => {
    if (!current) return;
    const owner = entries.find(
      (file) => file.kind === 'skill' && file !== current && current.path.startsWith(file.path.slice(0, -'SKILL.md'.length)),
    );
    setGroups((old) => new Set(old).add(owner ? 'Skills' : current.group));
    if (owner) setPackages((old) => new Set(old).add(owner.path.slice(0, -'/SKILL.md'.length)));
  }, [current?.path]);
  // Search results are never behind a heading.
  const shown = searching
    ? new Set(entries.filter((file) => file.kind === 'skill').map((file) => file.path.slice(0, -'/SKILL.md'.length)))
    : packages;
  return (
    <div className="layer-files" role="group" aria-label={layer.title + ' files'}>
      <FileSelector
        flat={searching || entries.length <= flatLimit}
        entries={entries}
        selected={selected}
        changes={changes}
        query=""
        openGroups={groups}
        toggleGroup={toggle(setGroups)}
        openPackages={shown}
        togglePackage={toggle(setPackages)}
        onSelect={onSelect}
      />
    </div>
  );
}

function ProjectLayers({
  client,
  row,
  initialView,
  onUnlayered,
  drafts,
  onDraft,
  onBusy,
  onPrimary,
  onRegister,
  onSkill,
  initialPath,
  onSelectFile,
}) {
  const id = row.id;
  const [view, setView] = useState(initialView);
  const layers = useMemo(() => {
    const missing =
      view.mode === 'personal' &&
      !view.layers.some((layer) => layer.id === 'checkout') &&
      [...drafts.values()].some((item) => item.layer === 'checkout');
    return missing ? [...view.layers, emptyCheckout] : view.layers;
  }, [view, drafts]);
  const [choice, setSelected] = useState(() => startingFile(layers, initialPath));
  // Someone can delete the subharness that is open.
  const selected = layers.some((layer) => layer.id === choice.layer) ? choice : firstFile(layers);
  const [open, setOpen] = useState(
    () => new Set([...layers.filter((layer) => layer.on).map((layer) => layer.id), selected.layer]),
  );
  const [query, setQuery] = useState('');
  const [switching, setSwitching] = useState('');
  const [said, setSaid] = useState('');
  const [clash, setClash] = useState('');
  const [failure, setFailure] = useState(null);
  const [creating, setCreating] = useState('');
  const [review, setReview] = useState(null);
  const [stray, setStray] = useState(null);
  const [epoch, setEpoch] = useState(0);
  const returning = useRef(false);
  const request = useRef(0);
  const finder = useRef(null);
  const page = useRef(null);
  const project = projectNames([view.repository])[0];

  // Every answer from the app is the whole page. The answer to a change always
  // counts, and makes any reading that is still on its way out of date.
  const update = useCallback(
    async (call, changed = false) => {
      const turn = ++request.current;
      const next = await call();
      if (changed) request.current++;
      else if (turn !== request.current) return next;
      // The checkout can lose its remote while this page is open.
      if (isLayered(next)) setView(next);
      else onUnlayered(next);
      return next;
    },
    [onUnlayered],
  );
  const reload = useCallback(() => update(() => client.projectLayers(id)), [client, id, update]);
  useEffect(() => {
    // Chats can switch subharnesses too, so coming back to the page rereads them.
    const refresh = () => {
      if (document.visibilityState !== 'hidden') reload().catch(() => {});
    };
    window.addEventListener('focus', refresh);
    return () => {
      window.removeEventListener('focus', refresh);
      request.current++;
    };
  }, [reload]);
  const focusReader = () =>
    requestAnimationFrame(() => {
      const reader = page.current?.querySelector('.wb-reader');
      reader?.focus({ preventScroll: true });
      reader?.scrollIntoView?.({ block: window.innerWidth <= 720 ? 'start' : 'nearest' });
    });
  useEffect(() => {
    // The save dialog and the button that opened it are both gone.
    if (returning.current) focusReader();
    returning.current = false;
  }, [epoch]);

  const installed = useInstalledSkills(client, view);
  // Where a layer's skills are kept: this project's own rules go by its name.
  const placeOf = useCallback(
    (layer) =>
      layer === 'project' ? view.repository : layer === 'release' ? (view.mode === 'personal' ? 'primary' : '') : layer,
    [view],
  );
  const contents = useMemo(
    () =>
      new Map(
        layers.map((layer) => {
          const changes = new Map();
          for (const [key, item] of drafts) if (item.layer === layer.id) changes.set(item.path, item.content);
          const files = [
            ...layer.files,
            ...[...changes.keys()]
              .filter((path) => !layer.files.some((file) => file.path === path))
              .map((path) => ({ path, source: layer.id, content: changes.get(path) })),
          ];
          const entries = files
            .filter((file) => !isSkillSource(file.path))
            .map((file) => ({ ...layerFileInfo(file), origin: originHost(installed, placeOf(layer.id), file.path) }));
          return [layer.id, { changes, entries }];
        }),
      ),
    [layers, drafts, installed, placeOf],
  );
  const lost = [...drafts].filter(([, item]) => !layers.some((layer) => layer.id === item.layer));
  const current = layers.find((layer) => layer.id === selected.layer);
  const release = useMemo(() => ({ id: current.id, files: current.files }), [current]);
  const elsewhere = useMemo(
    () =>
      layers
        .filter((layer) => layer.on && layer !== current)
        .flatMap((layer) =>
          layer.files.filter((file) => !file.replaced_by).map((file) => ({ ...file, source: layer.id })),
        )
        .filter((file) => !current.files.some((mine) => mine.path === file.path)),
    [layers, current],
  );
  const editable = current.id !== 'release';
  const key = fileKey(current.id, selected.path);
  const draft = drafts.get(key);

  function select(layer, path) {
    setSelected({ layer, path });
    setOpen((old) => new Set(old).add(layer));
    setQuery('');
    onSelectFile(fileKey(layer, path));
    focusReader();
  }
  function follow(path) {
    if (path === selected.path) return;
    const owner = current.files.some((file) => file.path === path) || contents.get(current.id).changes.has(path);
    select(owner ? current.id : elsewhere.find((file) => file.path === path)?.source || current.id, path);
  }
  async function change(layer, on, off, message) {
    if (switching) return;
    setSwitching(layer.id);
    setClash('');
    setSaid('');
    setFailure(null);
    onBusy(true);
    const name = (target) => (target === 'project' ? target : target.replace('shared/', ''));
    try {
      await update(() => client.switchLayers(id, view.repository, on.map(name), off.map(name)), true);
      setSaid(message);
    } catch (cause) {
      setFailure({ layer: layer.id, message: layer.title + ' was not changed. ' + cause.message });
      reload().catch(() => {});
    } finally {
      setSwitching('');
      onBusy(false);
    }
  }
  function flip(layer, on) {
    setSaid('');
    setFailure(null);
    if (on && layer.clashes?.length) return setClash(layer.id);
    return change(layer, on ? [layer.id] : [], on ? [] : [layer.id], (on ? 'On' : 'Off') + ' in ' + project + ' for new chats.');
  }
  function swap(layer) {
    const others = layer.clashes;
    document.getElementById('switch-' + layer.id)?.focus();
    change(
      layer,
      [layer.id],
      others.map((other) => 'shared/' + other.name),
      layer.title + ' replaced ' + listNames(others.map((other) => other.title)) + ' in ' + project + ' for new chats.',
    );
  }
  const load = useCallback(
    async (path) => {
      const listed = release.files.find((file) => file.path === path);
      const file = await client.readLayerFile(id, release.id, path);
      if (!listed || listed.revision !== file.revision) {
        reload().catch(() => {});
        throw new Error('This file just changed. Retry to open its current version.');
      }
      return file;
    },
    [client, id, release, reload],
  );
  function edit(layer, path, text, original) {
    const draftKey = fileKey(layer, path);
    const previous = drafts.get(draftKey);
    const before = previous ? previous.before : original?.content;
    onDraft(
      id,
      draftKey,
      before === text
        ? null
        : {
            layer,
            path,
            content: text,
            before,
            base: previous ? previous.base : original?.revision || '',
            executable: previous ? previous.executable : original?.executable,
            repository: previous ? previous.repository : view.repository,
          },
    );
  }

  const reach = (layer) => {
    if (layer.id === 'project') return 'Only ' + project;
    if (layer.id === 'checkout') return 'Only this checkout';
    if (layer.id === 'release') return view.mode === 'personal' ? 'Every project' : 'Pinned in this checkout';
    const names = projectNames(layer.projects || []);
    if (!names.length) return 'Not on in any project';
    return names.length > 3 ? 'On in ' + names.length + ' projects' : 'On in ' + listNames(names);
  };
  const file = current.files.find((item) => item.path === selected.path);
  const term = query.trim().toLowerCase();
  const matches = (text) => text?.toLowerCase().includes(term);

  function renderLayer(layer) {
    const { entries, changes } = contents.get(layer.id);
    const named = term && (matches(layer.title) || matches(layer.description));
    const found = term && !named ? entries.filter((item) => matches(item.path) || matches(item.title)) : entries;
    if (term && !named && !found.length) return null;
    const expanded = term ? !named || open.has(layer.id) : open.has(layer.id);
    const empty = layer.id === 'project' && !layer.files.length;
    const switchable = isShared(layer) || (layer.id === 'project' && !empty);
    return (
      <li key={layer.id} className={'layer' + (layer.on ? '' : ' layer-off') + (layer.id === 'checkout' ? ' layer-apart' : '')}>
        <div className="layer-row">
          <button
            type="button"
            className="layer-name"
            aria-expanded={expanded}
            title={layer.description}
            onClick={() =>
              setOpen((old) => {
                const next = new Set(old);
                if (!next.delete(layer.id)) next.add(layer.id);
                return next;
              })
            }
          >
            {expanded ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
            <span>{layer.title}</span>
            {!expanded && changes.size > 0 && <span className="wb-dot" aria-label="Unsaved edit" />}
          </button>
          {layer.suggested && <span className="layer-suggested">Suggested</span>}
          {switchable ? (
            <Switch
              id={'switch-' + layer.id}
              label={layer.title}
              checked={layer.on}
              busy={switching === layer.id}
              onChange={(on) => flip(layer, on)}
            />
          ) : (
            layer.id === 'release' && <span className="layer-always">Always on</span>
          )}
        </div>
        {clash === layer.id && layer.clashes?.length > 0 && (
          <div className="layer-clash" role="alert">
            {layer.clashes.map((other) => (
              <span key={other.name}>
                {layer.title} and {other.title} both have {itemName(other.item)}. Only one can be on.
              </span>
            ))}
            <button type="button" onClick={() => swap(layer)}>
              Use {layer.title} instead
            </button>
          </div>
        )}
        {failure?.layer === layer.id && (
          <p className="wb-error" role="alert">
            {failure.message}
          </p>
        )}
        {layer.problem && <p className="wb-error">{layer.problem}</p>}
        {expanded && found.length > 0 && (
          <LayerFiles
            layer={layer}
            entries={found}
            changes={changes}
            selected={layer.id === current.id ? selected.path : ''}
            searching={Boolean(term && !named)}
            onSelect={(path) => select(layer.id, path)}
          />
        )}
        {expanded && empty && !entries.length && (
          <button type="button" className="wb-add layer-first" onClick={() => setCreating('project')}>
            <Plus size={14} />
            Write the first rules
          </button>
        )}
      </li>
    );
  }
  const rows = layers.map(renderLayer).filter(Boolean);
  const places = layers
    .filter((layer) => layer.id === 'project' || isShared(layer))
    .map((layer) => layerPlace(layer, contents.get(layer.id).entries));
  const create = () => setCreating(places.some((place) => place.id === current.id) ? current.id : 'project');
  const inPrimary = !editable && view.mode === 'personal';
  const unread = file?.replaced_by
    ? 'Replaced by ' + file.replaced_by + ', so agents here do not get this file.'
    : !current.on
      ? 'Off in ' + project + ', so agents here do not get this file.'
      : '';
  return (
    <>
      {(view.mode !== 'personal' || lost.length > 0) && (
        <div className="extension-actions">
          {view.mode !== 'personal' && <button onClick={() => onRegister(id)}>Use personal harness</button>}
          {lost.map(([lostKey, item]) => (
            <span key={lostKey} role="alert">
              {isShared({ id: item.layer })
                ? 'The subharness for your edit to ' + item.path + ' was deleted.'
                : 'This project no longer uses ' + item.path + ', which you edited.'}{' '}
              <button onClick={() => setStray(lostKey)}>Show edit</button>{' '}
              <button onClick={() => onDraft(id, lostKey, null)}>Discard edit</button>
            </span>
          ))}
        </div>
      )}
      <div className="wb-files wb-layered" ref={page}>
        <aside className="wb-sidebar" aria-label="Harness contents">
          <div className="wb-sidehead">
            <h2>What agents follow here</h2>
            <button
              type="button"
              aria-label="New file"
              title="New file"
              onClick={create}
            >
              <Plus size={16} />
            </button>
          </div>
          <label className="wb-find">
            <Search size={15} />
            <input
              ref={finder}
              aria-label="Find a file or subharness"
              placeholder="Find a file or subharness"
              value={query}
              onChange={(event) => setQuery(event.target.value)}
            />
          </label>
          {rows.length ? (
            <>
              <p className="layer-caption">Top wins when rules differ</p>
              <ol className="layers wb-groups">{rows}</ol>
            </>
          ) : (
            <p className="layer-caption">No matching files or subharnesses.</p>
          )}
          <p className="layer-said" role="status">
            {said}
          </p>
        </aside>
        <WorkbenchFiles
          key={current.id + ':' + epoch}
          contents={false}
          release={release}
          editable={editable}
          changes={contents.get(current.id).changes}
          initialPath={selected.path}
          onSelectFile={follow}
          onCreateFile={(path) => select(current.id, path)}
          onNew={create}
          describeFile={layerFileInfo}
          loadFile={load}
          linkFiles={elsewhere}
          reach={reach(current)}
          banner={(path) => (
            <SkillOrigin
              skills={installed}
              place={placeOf(current.id)}
              path={path}
              disabled={Boolean(switching)}
              onAction={onSkill}
            />
          )}
          onFind={() => {
            finder.current?.scrollIntoView?.({ block: 'center' });
            finder.current?.focus();
          }}
          onChange={(path, text, original) => edit(current.id, path, text, original)}
          readOnlyNote={
            unread || inPrimary ? (
              <>
                {unread}{' '}
                {inPrimary && (
                  <button className="text-button" onClick={() => onPrimary(selected.path)}>
                    Open in primary harness
                  </button>
                )}
              </>
            ) : undefined
          }
          actions={
            draft && (
              <button type="button" className="primary" onClick={() => setReview(key)}>
                Review and save
              </button>
            )
          }
        />
      </div>
      {creating && (
        <NewFile
          places={places}
          initialPlace={creating}
          onClose={() => setCreating('')}
          onCreate={(path, content, place) => {
            edit(place, path, content);
            setCreating('');
            select(place, path);
          }}
        />
      )}
      {review && drafts.get(review) && (
        <SaveLayerFile
          client={client}
          id={id}
          view={view}
          layer={layers.find((layer) => layer.id === drafts.get(review).layer)}
          draft={drafts.get(review)}
          project={project}
          waiting={Boolean(switching)}
          reload={reload}
          update={update}
          onBusy={onBusy}
          onRebase={(next) => {
            onDraft(id, review, next);
            setEpoch((n) => n + 1);
          }}
          onClose={() => setReview(null)}
          onDone={(message) => {
            const { layer, path } = drafts.get(review);
            onDraft(id, review, null);
            setReview(null);
            returning.current = true;
            setEpoch((n) => n + 1);
            setSaid(message);
            if (!message && !view.layers.some((item) => item.id === layer && item.files.some((f) => f.path === path)))
              setSelected(firstFile(view.layers));
          }}
        />
      )}
      {stray && drafts.get(stray) && (
        <Dialog title={'Your edit to ' + drafts.get(stray).path} onClose={() => setStray(null)}>
          <p>Copy anything you want to keep into another file.</p>
          <pre className="skill-source">{drafts.get(stray).content}</pre>
          <div className="form-actions">
            <button
              onClick={() => {
                onDraft(id, stray, null);
                setStray(null);
              }}
            >
              Discard edit
            </button>
            <button onClick={() => setStray(null)}>Back</button>
          </div>
        </Dialog>
      )}
    </>
  );
}

function SaveLayerFile({
  client,
  id,
  view,
  layer,
  draft,
  project,
  waiting,
  reload,
  update,
  onBusy,
  onRebase,
  onClose,
  onDone,
}) {
  const [working, setWorking] = useState(false);
  const [error, setError] = useState('');
  const [conflict, setConflict] = useState(null);
  // Identical copies that share a project change together. A new file belongs to
  // the skill or tool around it.
  const item = draft.path.split('/').slice(0, 2).join('/');
  const copies = layer?.files.find((file) => file.path.split('/').slice(0, 2).join('/') === item)?.same_in || [];
  const reached = [...new Set([layer, ...copies].flatMap((one) => one?.projects || []))].sort();
  // The projects this dialog has named. The page rereads itself while it is
  // open, so any other project needs a fresh yes.
  const [agreed, setAgreed] = useState(reached);
  const locked = useRef(false);
  if (!layer) return null;
  const issue = validateWorkbenchFile(draft.path, draft.content, draft.before);
  const shared = isShared(layer);
  const added = reached.filter((name) => !agreed.includes(name));
  const listed = reached.filter((name) => agreed.includes(name));
  const reachedNames = projectNames(reached);
  const namesOf = (ids) => ids.map((name) => reachedNames[reached.indexOf(name)]);
  const names = namesOf(listed);
  // A checkout can move to another project, for example when its fork is found.
  const moved = layer.id === 'project' && draft.repository !== view.repository;
  const [wrote, now] = projectNames([draft.repository || '', view.repository]);
  const target = !shared
    ? layer.id === 'project'
      ? 'Save to ' + project
      : 'Save in this checkout'
    : names.length > 1
      ? 'Save for ' + names.length + ' projects'
      : names.length
        ? 'Save for ' + names[0]
        : 'Save';
  const close = () => !locked.current && onClose();
  async function save() {
    if (issue || waiting || moved || added.length || locked.current) return;
    locked.current = true;
    setWorking(true);
    onBusy(true);
    setError('');
    try {
      const next = await update(
        () =>
          client.saveLayerFile(id, view.repository, {
            layer: layer.id,
            file: draft.path,
            content: draft.content,
            base: draft.base,
            executable: draft.executable,
            // The app refuses a save that reaches a project not listed here.
            projects: listed,
          }),
        true,
      );
      const saved = next.layers.find((item) => item.id === layer.id);
      const used = saved?.on && saved.files.some((item) => item.path === draft.path && !item.replaced_by);
      onDone('Saved ' + draft.path + '.' + (used && layer.id !== 'checkout' ? ' New chats use it.' : ''));
    } catch (cause) {
      try {
        const next = await reload();
        const latest = next?.layers.find((one) => one.id === layer.id)?.projects || [];
        // The dialog itself asks about projects that were added.
        if (!latest.some((name) => !listed.includes(name))) setError(cause.message);
        if (cause.status === 409)
          setConflict({
            file: await client.readLayerFile(id, layer.id, draft.path).catch((missing) => {
              if (missing.status === 404) return null;
              throw missing;
            }),
          });
      } catch (readError) {
        setError(cause.message + ' ' + readError.message);
      }
    } finally {
      locked.current = false;
      setWorking(false);
      onBusy(false);
    }
  }
  return (
    <Dialog title={'Review ' + draft.path} onClose={close}>
      <p>
        {layer.id === 'project' && !moved && (
          <>
            Changes <strong>{project}</strong> only.
          </>
        )}
        {layer.id === 'checkout' && 'Changes this checkout only. Commit the file in Git to share it.'}
        {shared &&
          !added.length &&
          (copies.length ? (
            <>
              {listNames([layer.title, ...copies.map((copy) => copy.title)])} have the same{' '}
              {item.split('/')[1]}, so this changes {copies.length > 1 ? 'all of them' : 'both'}. They are on in{' '}
              <strong>{listNames(names)}</strong>.
            </>
          ) : names.length ? (
            <>
              {layer.title} is on in <strong>{listNames(names)}</strong>.
              {names.length > 1 ? ' This changes ' + (names.length === 2 ? 'both' : 'all') + ' of them.' : ''}
            </>
          ) : (
            layer.title + ' is not on in any project yet.'
          ))}
      </p>
      {moved && (
        <div className="layer-clash" role="alert">
          <span>
            This checkout now belongs to {now}. You wrote this for {wrote}.
          </span>
          <button type="button" onClick={() => onRebase({ ...draft, repository: view.repository })}>
            Use it for {now}
          </button>
        </div>
      )}
      {added.length > 0 && (
        <div className="layer-clash" role="alert">
          <span>
            {listNames([layer.title, ...copies.map((copy) => copy.title)])} {copies.length ? 'are' : 'is'} now on in{' '}
            {listNames(reachedNames)}. Saving changes{' '}
            {reached.length === 1 ? 'it' : reached.length === 2 ? 'both' : 'all of them'}.
          </span>
          <button type="button" onClick={() => setAgreed(reached)}>
            Include {listNames(namesOf(added))}
          </button>
        </div>
      )}
      <FileDiff before={draft.before ?? ''} after={draft.content} />
      {issue && <p role="alert">{issue}</p>}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      {conflict && (
        <section>
          <h3>Current version</h3>
          <pre className="skill-source">{conflict.file?.content ?? '(file deleted)'}</pre>
          <button
            onClick={() => {
              onRebase({
                ...draft,
                before: conflict.file?.content,
                base: conflict.file?.revision || '',
                executable: conflict.file?.executable ?? draft.executable,
              });
              setConflict(null);
              setError('');
            }}
          >
            Compare my edit with this version
          </button>
        </section>
      )}
      <div className="form-actions">
        <button disabled={working} onClick={() => onDone('')}>
          Discard edit
        </button>
        <button disabled={working} onClick={close}>
          Back
        </button>
        <button className="primary" disabled={working || waiting || Boolean(issue || conflict || moved || added.length)} onClick={save}>
          {working ? 'Saving…' : target}
        </button>
      </div>
    </Dialog>
  );
}
