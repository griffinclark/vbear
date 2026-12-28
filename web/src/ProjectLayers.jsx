import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ChevronDown, ChevronRight, Plus } from 'lucide-react';
import { Dialog } from './Dialog';
import { FileDiff } from './NotebookReview';
import { RepositoryWorkbench } from './RepositoryWorkbench';
import { NewFile, showReader, WorkbenchFiles } from './WorkbenchFiles';
import { FileTools, foundFiles, PadBoard, Pads, usePadFilters } from './Pads';
import { originHost, SkillOrigin, useInstalledSkills } from './SkillOrigin';
import { Switch } from './ui';
import { useTopics } from './useTopics';
import { bestMatch, matchPad, newFileName, padList } from './lib/pads';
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
import { MissingProject } from './MissingProject';
import { oneColumn } from './lib/places';
import { isSkillSource } from './lib/skills';
import { createDocument, validateWorkbenchFile } from './lib/workbenchFiles';
import './project-layers.css';

const noDrafts = new Map();
const firstRules = createDocument('instructions', 'Project rules', 'project.md');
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
        setState((old) => ({
          ...(old.ready && !isLayered(old.view) && !cause.gone ? old : {}),
          error: cause.message,
          gone: cause.gone,
        })),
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
  if (state.gone)
    return (
      <MissingProject
        row={row}
        detail={state.error}
        edited={drafts.size > 0}
        onSettle={props.onSettle}
        onRetry={() => setAttempt((n) => n + 1)}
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

const unread = { topics: new Map(), textOf: () => undefined };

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

function ProjectLayers({
  client,
  row,
  index,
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
  onNotice,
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
  const filters = usePadFilters();
  // A phone has room for the pads or for one file.
  const [showing, setShowing] = useState(Boolean(parseKey(initialPath || '').path));
  const [switching, setSwitching] = useState('');
  const [clash, setClash] = useState('');
  const [failure, setFailure] = useState(null);
  const [creating, setCreating] = useState('');
  // The new file that opens ready to write in.
  const [started, setStarted] = useState('');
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
    requestAnimationFrame(() => showReader(page.current?.querySelector('.wb-reader')));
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
              .map((path) => ({ path, source: layer.id, content: changes.get(path), sortTitle: newFileName(path) })),
          ];
          const entries = files
            .filter((file) => !isSkillSource(file.path))
            .map((file) => ({ ...layerFileInfo(file), origin: originHost(installed, placeOf(layer.id), file.path) }));
          return [layer.id, { changes, entries, pads: padList(entries) }];
        }),
      ),
    [layers, drafts, installed, placeOf],
  );
  const searching = Boolean(filters.topic || filters.query.trim());
  // Files of a closed layer are only read when a search or topic has to find them.
  const groups = useMemo(
    () =>
      layers
        .filter((layer) => layer.id === 'release' || searching || open.has(layer.id))
        .map((layer) => ({ id: layer.id, own: layer.id !== 'release', files: layer.files })),
    [layers, open, searching],
  );
  const known = useTopics({
    client,
    digest: view.mode === 'personal' ? index.primary : row.digest,
    groups,
    read: (file) => client.readLayerFile(id, file.group, file.path),
  });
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

  // Back and Forward change the address, and with it the open file.
  const address = useRef(initialPath || '');
  useEffect(() => {
    const next = initialPath || '';
    if (next === address.current) return;
    address.current = next;
    setShowing(Boolean(parseKey(next).path));
    setCreating('');
    setReview(null);
    setStray(null);
    if (next === key) return;
    const place = startingFile(layers, next);
    setSelected(place);
    setOpen((old) => new Set(old).add(place.layer));
    setStarted('');
  }, [initialPath]);

  function select(layer, path) {
    const again = fileKey(layer, path) === key && (showing || !oneColumn());
    setSelected({ layer, path });
    setOpen((old) => new Set(old).add(layer));
    setShowing(true);
    setStarted('');
    onNotice('');
    onSelectFile(fileKey(layer, path), { replace: again });
    focusReader();
  }
  // On a phone the pads are a place of their own. The file just left stays the current one.
  function showPads() {
    setShowing(false);
    if (!oneColumn() || !address.current) return;
    address.current = '';
    onSelectFile('');
  }
  function start(layer, path, content) {
    edit(layer, path, content);
    select(layer, path);
    setStarted(fileKey(layer, path));
    setEpoch((n) => n + 1);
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
    onNotice('');
    setFailure(null);
    onBusy(true);
    const name = (target) => (target === 'project' ? target : target.replace('shared/', ''));
    try {
      await update(() => client.switchLayers(id, view.repository, on.map(name), off.map(name)), true);
      onNotice(message);
    } catch (cause) {
      setFailure({ layer: layer.id, message: layer.title + ' was not changed. ' + cause.message });
      reload().catch(() => {});
    } finally {
      setSwitching('');
      onBusy(false);
    }
  }
  function flip(layer, on) {
    onNotice('');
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
  const term = filters.query.trim().toLowerCase();
  const matches = useMemo(() => {
    if (!filters.active) return null;
    const has = (text) => text?.toLowerCase().includes(term);
    return new Map(
      layers.map((layer) => {
        // The name of a subharness stands for all of its files.
        const named = Boolean(term) && (has(layer.title) || has(layer.description));
        const wanted = named ? { ...filters, query: '' } : filters;
        const { topics, textOf } = known.get(layer.id) || unread;
        const found = contents
          .get(layer.id)
          .pads.map((pad) => [pad, matchPad(pad, wanted, topics, (item) => item.content ?? textOf(item))]);
        return [layer.id, { named, pads: new Map(found.filter(([, match]) => match)) }];
      }),
    );
  }, [layers, contents, known, filters.query, filters.topic, filters.type]);
  const count = matches ? [...matches.values()].reduce((sum, layer) => sum + layer.pads.size, 0) : 0;
  const named = matches ? [...matches.values()].some((layer) => layer.named) : false;
  // Enter opens the best match, from the highest layer that has it.
  let best;
  if (term)
    for (const layer of layers) {
      const { pads } = matches.get(layer.id);
      const pad = bestMatch(contents.get(layer.id).pads, pads);
      if (pad && (!best || pads.get(pad).score > best.score)) best = { ...pads.get(pad), pad, layer: layer.id };
    }
  function openFirst() {
    if (best) select(best.layer, (best.part || best.pad.file).path);
  }

  function renderLayer(layer) {
    const { entries, changes, pads } = contents.get(layer.id);
    const found = matches?.get(layer.id).pads;
    const expanded = open.has(layer.id) || Boolean(found?.size && !matches.get(layer.id).named);
    // Without a filter, a lit pad is a file that agents here get.
    const stateOf = (pad) =>
      found
        ? { lit: found.has(pad), skip: !found.has(pad), best: pad === best?.pad, part: found.get(pad)?.part }
        : { lit: layer.on && !pad.file.replaced_by };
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
            {expanded ? <ChevronDown size={16} /> : <ChevronRight size={16} />}
            <span className="name">{layer.title}</span>
            {!expanded && changes.size > 0 && <small>Edited</small>}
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
              <span>
                Use <span className="name">{layer.title}</span> instead
              </span>
            </button>
          </div>
        )}
        {failure?.layer === layer.id && (
          <p className="wb-error" role="alert">
            {failure.message}
          </p>
        )}
        {layer.problem && <p className="wb-error">{layer.problem}</p>}
        {expanded && pads.length > 0 && (
          <div role="group" aria-label={layer.title + ' files'}>
            <Pads
              pads={pads}
              about={known.get(layer.id)?.topics}
              stateOf={stateOf}
              isChanged={(path) => changes.has(path)}
              isNew={(path) => !layer.files.some((item) => item.path === path)}
              selected={layer.id === current.id ? selected.path : ''}
              onSelect={(path) => select(layer.id, path)}
            />
          </div>
        )}
        {expanded && empty && !entries.length && (
          <button type="button" className="wb-add layer-first" onClick={() => start('project', 'project.md', firstRules)}>
            <Plus size={14} />
            Write the first rules
          </button>
        )}
      </li>
    );
  }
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
      <div className={'wb-files wb-layered' + (showing ? ' wb-files-open' : '')} ref={page}>
        <FileTools
          label="Find a file or subharness"
          filters={filters}
          finder={finder}
          onFirst={openFirst}
          onNew={create}
          reading={showing}
        />
        <aside className="wb-side" aria-label="Harness contents">
          <button type="button" className="wb-skip" onClick={focusReader}>
            Skip to the open file
          </button>
          <PadBoard
            filters={filters}
            types={new Set(layers.flatMap((layer) => contents.get(layer.id).pads.map((pad) => pad.file.group)))}
            current={fileKey(current.id, selected.path)}
            status={foundFiles(count, matches && !count && !named, known.reading)}
          >
            <div className="layer-caption">
              <h2>What agents follow here</h2>
              <p>Top wins when rules differ</p>
            </div>
            <ol className="layers">{layers.map(renderLayer)}</ol>
          </PadBoard>
        </aside>
        <WorkbenchFiles
          key={current.id + ':' + epoch}
          contents={false}
          release={release}
          editable={editable}
          changes={contents.get(current.id).changes}
          initialPath={selected.path}
          initialMode={started === key ? 'edit' : 'page'}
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
            showPads();
            requestAnimationFrame(() => finder.current?.focus());
          }}
          onBack={() => {
            showPads();
            requestAnimationFrame(() => page.current?.querySelector('.pad[aria-current]')?.focus());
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
              <button type="button" className="wb-key wb-go" onClick={() => setReview(key)}>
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
            setCreating('');
            start(place, path, content);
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
            setStarted('');
            setEpoch((n) => n + 1);
            onNotice(message);
            if (!message && !view.layers.some((item) => item.id === layer && item.files.some((f) => f.path === path)))
              setSelected(firstFile(view.layers));
          }}
        />
      )}
      {stray && drafts.get(stray) && (
        <Dialog title={<>Your edit to <span className="name">{drafts.get(stray).path}</span></>} onClose={() => setStray(null)}>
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
  const place = !shared
    ? layer.id === 'project'
      ? project
      : ''
    : names.length > 1
      ? names.length + ' projects'
      : names[0] || '';
  const verb = shared ? (place ? 'Save for ' : 'Save') : place ? 'Save to ' : 'Save in this checkout';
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
    <Dialog title={<>Review <span className="name">{draft.path}</span></>} onClose={close}>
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
            <span>
              Use it for <span className="name">{now}</span>
            </span>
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
            <span>
              Include <span className="name">{listNames(namesOf(added))}</span>
            </span>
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
        <button className="go" disabled={working || waiting || Boolean(issue || conflict || moved || added.length)} onClick={save}>
          {working ? 'Saving…' : <span>{verb}{place && <span className="name">{place}</span>}</span>}
        </button>
      </div>
    </Dialog>
  );
}
