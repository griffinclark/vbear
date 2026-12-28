import { useCallback, useEffect, useRef, useState } from 'react';
import { Check } from 'lucide-react';
import { Brand } from './Brand';
import { describeFile } from './lib/harness';
import { padAngle, padColors } from './lib/pads';
import {
  agentIn, count, nextStep, projectAdded, sentence, setupSteps, stepDone, toolNames, toolSites, toolsNamed, usesCodex, word,
} from './lib/setup';
import './workbench-files.css';
import './setup.css';

const question = 'Which vbear harness is active here?';
const wait = (ms) => new Promise((done) => setTimeout(done, ms));
const beat = 90;
const guide = 'https://github.com/griffinclark/vbear/blob/main/docs/guide.md#remove-vbear';

const colors = { rules: ['writing'], claude: ['design'], codex: ['building'], both: ['design', 'building'], project: ['shipping'], try: ['checking'] };
const starter = {
  'AGENTS.md': ['building', 'How to work, in every project.'],
  'lifecycle.md': ['shipping', 'The order of work.'],
  'fix-a-bug': ['fixing', 'When something is broken.'],
  'review-a-change': ['checking', 'Before a change is merged.'],
  'write-a-commit': ['writing', 'When work is ready to save.'],
};
const adds = {
  claude: [
    ['local plugin', 'Every new chat starts with your rules.'],
    ['/vbear- commands', 'Type /vbear-harness-update to change a rule from any chat.'],
    ['works in every folder', 'You don’t have to add projects one by one.'],
  ],
  codex: [
    ['section in AGENTS.md', 'Every new chat starts with your rules. The rest of the file stays as it is.'],
    ['$vbear- commands', 'Type $vbear-harness-update to change a rule from any chat.'],
    ['works in projects you add', 'You add projects in the next step.'],
  ],
};

const segments = { 1: 'bc', 2: 'abged', 3: 'abgcd', 4: 'fgbc', 5: 'afgcd', 6: 'afgedc' };
const shapes = {
  a: 'M4 2h14l-3 4H7z', b: 'M19 3v15l-2 2-2-3V7z', c: 'M19 37V22l-2-2-2 3v10z', d: 'M4 38h14l-3-4H7z',
  e: 'M3 37V22l2-2 2 3v10z', f: 'M3 3v15l2 2 2-3V7z', g: 'M5.5 20L8 18h6l2.5 2L14 22H8z',
};
function Digit({ value }) {
  return (
    <svg className="setup-digit" viewBox="0 0 22 40" role="img" aria-label={'Step ' + value}>
      {Object.entries(shapes).map(([name, d]) => (
        <path key={name} d={d} opacity={segments[value]?.includes(name) ? 1 : 0.08} />
      ))}
    </svg>
  );
}

/** Fills in from the ground up as steps are done. */
function Griffin({ part }) {
  // Whole pixels of the 64 pixel drawing.
  const hidden = 100 - Math.round(part * 64) / 0.64;
  return (
    <div className="setup-griffin" aria-hidden="true">
      <img src="/griffin-ink.svg" alt="" />
      <img src="/griffin-ink.svg" alt="" style={{ clipPath: 'inset(' + hidden + '% 0 0 0)' }} />
    </div>
  );
}

function Tick() {
  return <Check className="setup-tick" strokeWidth={2.75} aria-hidden="true" />;
}

const tint = (topics, key) => {
  const [from, to] = padColors(topics);
  return { '--from': from, '--to': to, '--angle': padAngle(key) + 'deg' };
};

/** `look` is lit, unlit or now. Only a pad with `onPress` can be pressed. */
function SetupPad({ title, note, state, look = 'unlit', topics = [], size = '', onPress, children }) {
  const Tag = onPress ? 'button' : 'div';
  return (
    <Tag className={'setup-pad setup-' + look + ' ' + size} style={tint(topics, title)} onClick={onPress}>
      <span className="setup-pad-text">
        {title}
        {note && <small>{note}</small>}
      </span>
      {children}
      {state && <span className="setup-state">{state}</span>}
    </Tag>
  );
}

function Rows({ rows }) {
  return (
    <dl className="setup-rows">
      {rows.map(([name, value]) => (
        <div key={name}>
          <dt>{name}</dt>
          <dd>{value}</dd>
        </div>
      ))}
    </dl>
  );
}

const explain = (cause) =>
  cause.status ? cause.message : 'vbear stopped. Run vbear in a terminal again and use the page that it opens.';

export function Setup({ client, primary, onChanged, onImport, onClose }) {
  const [state, setState] = useState(null);
  const [tool, setTool] = useState('');
  const [step, setStep] = useState('tool');
  const [skipped, setSkipped] = useState([]);
  const [asking, setAsking] = useState('');
  const [missed, setMissed] = useState(false);
  const [now, setNow] = useState(null);
  const [fail, setFail] = useState(null);
  const [made, setMade] = useState(null);
  const [folder, setFolder] = useState(null);
  const [copied, setCopied] = useState('');
  const live = useRef(false);
  const page = useRef(null);
  const opened = useRef(false);
  const digest = primary?.digest;
  const picked = useRef(tool);
  picked.current = tool;

  const load = useCallback(async () => {
    try {
      const next = await client.setup();
      if (live.current) {
        setState(next);
        setFail(null);
      }
      return next;
    } catch (cause) {
      if (live.current) setFail({ step: 'load', message: explain(cause) });
      return null;
    }
  }, [client]);
  // An import saves the rules from a dialog outside this page.
  useEffect(() => {
    live.current = true;
    load().then((next) => {
      if (live.current && next?.harness) setStep((old) => (old === 'rules' ? nextStep(picked.current, next) : old));
    });
    return () => {
      live.current = false;
    };
  }, [load, digest]);

  // A press can remove the pad that had the focus.
  useEffect(() => {
    if (!state) return;
    // Opening the page leaves the focus where it is.
    if (!opened.current) {
      opened.current = true;
      return;
    }
    const field = page.current.querySelector('.setup-stage input');
    if (!field && document.activeElement !== document.body) return;
    const next = field ?? page.current.querySelector('.setup-go > .setup-pad') ?? page.current.querySelector('.setup-stage button');
    next?.focus({ preventScroll: true });
  }, [state, step, asking, folder]);

  const busy = Boolean(now);
  const steps = setupSteps(tool);
  const at = steps.includes(step) ? step : 'tool';
  const finished = Boolean(copied);
  const done = (id) => (id === 'try' ? finished : Boolean(state) && stepDone(id, tool, state));

  function visit(id) {
    setFail(null);
    setFolder(null);
    setStep(id);
  }
  function pick(command) {
    setTool(command);
    setAsking('');
    setSkipped([]);
    setCopied('');
    visit(nextStep(command, state));
  }
  function skip(id) {
    const put = [...skipped, id];
    setSkipped(put);
    visit(nextStep(tool, state, put));
  }
  async function lookAgain() {
    const next = await load();
    const found = Boolean(next && agentIn(next, asking)?.found);
    setMissed(!found);
    if (found) setAsking('');
  }

  /** Does one part of setup. Its pads blink until vbear answers, then light one by one. */
  async function work(id, pads, run) {
    setFail(null);
    setNow({ step: id, lit: 0 });
    try {
      const change = await run();
      for (let lit = 1; lit <= pads; lit++) {
        if (!live.current) return;
        setNow({ step: id, lit });
        await wait(beat);
      }
      if (!live.current) return;
      const next = change(state);
      setState(next);
      setFolder(null);
      const left = skipped.filter((item) => item !== id);
      setSkipped(left);
      setStep(nextStep(tool, next, left));
      // The editor lists harnesses and projects too.
      await onChanged().catch(() => {});
    } catch (cause) {
      if (live.current) setFail({ step: id, message: explain(cause) });
    } finally {
      if (live.current) setNow(null);
    }
  }
  const useStarter = () =>
    work('rules', files.length, async () => {
      const { harness } = await client.setUp('harness');
      setMade(harness);
      return (old) => ({ ...old, harness });
    });
  const connect = (command) =>
    work(command, adds[command].length, async () => {
      const { agent } = await client.setUp('agent', { agent: command });
      return (old) => ({ ...old, agents: old.agents.map((item) => (item.command === command ? agent : item)) });
    });
  const add = (path) =>
    work('project', 1, async () => {
      const { project } = await client.setUp('project', path ? { path } : {});
      return (old) => ({ ...old, project });
    });
  async function copy() {
    try {
      await navigator.clipboard.writeText(question);
      setCopied('copied');
    } catch {
      setCopied('select it to copy');
    }
  }

  const files = state ? [...state.starter.rules, ...state.starter.skills] : [];
  /** How a pad looks while its step is worked on. */
  const look = (id, i) => (now?.step === id ? (i < now.lit ? 'lit' : 'now') : done(id) ? 'lit' : 'unlit');
  const next = { label: 'next', calm: true, press: () => visit(nextStep(tool, state, skipped)) };
  const problem = fail && <pre className="setup-problem">{fail.message}</pre>;

  function toolView() {
    const pad = (command) => {
      const agent = agentIn(state, command);
      return (
        <SetupPad
          key={command} title={toolNames[command]} size="setup-tool" topics={colors[command]} look={agent.found ? 'lit' : 'unlit'}
          state={!agent.found ? 'not found on this computer' : agent.connected ? <><Tick />connected</> : tool === command ? <><Tick />your pick</> : 'found on this computer'}
          onPress={() => {
            setMissed(false);
            if (agent.found) pick(command);
            else setAsking(command);
          }}
        />
      );
    };
    const both = state.agents.every((agent) => agent.found);
    const none = !state.agents.some((agent) => agent.found);
    const name = toolNames[asking];
    return {
      pads: [
        pad('claude'),
        pad('codex'),
        both ? (
          <SetupPad key="both" title="both" note="They follow the same rules." size="setup-full" topics={colors.both} look="lit" onPress={() => pick('both')} />
        ) : (
          <div key="both" className="setup-hole setup-full" />
        ),
      ],
      title: asking ? name + ' isn’t here yet.' : 'Which tool do you use?',
      body: asking ? (
        <>
          <p>vbear looked for the <code>{asking}</code> command and didn’t find it. Install {name}, then check again.</p>
          <div className="setup-ask">
            <span>Get {name}</span>
            <a href={toolSites[asking]} target="_blank" rel="noreferrer">open its site</a>
          </div>
          <div className="setup-ask">
            <span>Installed it?</span>
            <button onClick={lookAgain}>check again</button>
          </div>
          {missed && <p>Still not found. If you just installed it, stop vbear with Control-C, then run it again from a new terminal.</p>}
        </>
      ) : (
        <>
          <p>vbear gives your coding agent one set of rules to follow. Pick yours, and setup shows only the steps it needs.</p>
          <p>{none ? 'Neither one was found on this computer. Press the one you want.' : 'You can add the other one later.'}</p>
        </>
      ),
    };
  }

  function rulesView() {
    const { harness } = state;
    if (harness && !made)
      return {
        pads: <SetupPad title={harness.name} note={summary} size="setup-whole" topics={colors.rules} look="lit" state={<><Tick />version {harness.version}</>} />,
        go: next,
        title: 'You already have rules.',
        body: <p>{toolsNamed(tool)} will follow {harness.name} {harness.version}. Setup leaves it as it is.</p>,
      };
    const { rules, skills } = state.starter;
    return {
      pads: [
        ...files.map((file, i) => {
          const [topic, note] = starter[file] ?? [];
          const out = made?.left_out?.includes(file);
          return (
            <SetupPad
              key={file} title={describeFile(skills.includes(file) ? file + '/SKILL.md' : file).title} topics={topic ? [topic] : []}
              note={out ? 'Left out. This project has its own.' : note} look={out ? 'unlit' : look('rules', i)}
            />
          );
        }),
        files.length % 2 ? <div key="hole" className="setup-hole" /> : null,
      ],
      go: harness ? next : { label: 'use the starter', busy: 'saving…', press: useStarter },
      side: !harness && <button className="setup-plain" onClick={onImport}>import a file instead</button>,
      title: fail ? 'Your rules weren’t saved.' : 'Start with ' + count(files.length, 'small file') + '.',
      body: fail ? problem : (
        <>
          <p>{toolsNamed(tool)} will follow these. {sentence(word(rules.length))} {rules.length === 1 ? 'is a rule' : 'are rules'}, and {word(skills.length)} {skills.length === 1 ? 'is a skill for a common job' : 'are skills for common jobs'}.</p>
          <p>They’re yours. You can change every word later.</p>
        </>
      ),
    };
  }

  function agentView(command) {
    const name = toolNames[command];
    const { home, connected } = agentIn(state, command);
    const other = tool === 'both' && toolNames[command === 'claude' ? 'codex' : 'claude'];
    const file = (path) => <code>{home + '/' + path}</code>;
    return {
      pads: adds[command].map(([title, note], i) => (
        <SetupPad key={title} title={title} note={note} size="setup-full" topics={colors[command]} look={look(command, i)} />
      )),
      go: connected ? next : { label: fail ? 'try again' : 'connect ' + name, busy: 'connecting…', press: () => connect(command) },
      side: fail && other && (
        <button className="setup-plain" onClick={() => pick(command === 'claude' ? 'codex' : 'claude')}>go on without {name}</button>
      ),
      title: fail ? name + ' didn’t connect.' : connected ? name + ' is connected.' : 'Connect ' + name + '.',
      body: fail ? (
        <>
          <p>Update {name} and check that it starts. Then press try again.</p>
          {problem}
          {other && command === 'codex' && agentIn(state, 'claude').connected && <p>Claude Code is connected and works now.</p>}
        </>
      ) : (
        <>
          <p>{connected ? 'vbear added the three things on the pads.' : 'One press adds the three things on the pads.'} Nothing leaves this computer.</p>
          <Rows
            rows={
              command === 'claude'
                ? [['Plugin', <code>vbear@vbear-local</code>], ['Commands', file('skills/vbear-…')]]
                : [['Rules', <>a section in {file('AGENTS.md')}</>], ['Commands', file('skills/vbear-…')], ['Settings', 'which skills Codex loads']]
            }
          />
          <p>You can undo it later. <a href={guide} target="_blank" rel="noreferrer">The guide</a> says how.</p>
        </>
      ),
    };
  }

  function projectView() {
    const { project } = state;
    const added = projectAdded(project);
    const pinned = project.status === 'pinned';
    const typing = folder !== null || project.status === 'none';
    const path = folder ?? '';
    const later = !added && <button className="setup-plain" onClick={() => skip('project')}>not now</button>;
    const reach = <p>Codex follows your rules only in projects you add.{tool === 'both' && ' Claude Code already works everywhere.'}</p>;
    if (typing) {
      const send = () => path.trim() && !busy && add(path.trim());
      return {
        pads: (
          <form className={'setup-pad setup-whole setup-' + (now ? 'now' : 'unlit')} onSubmit={(event) => { event.preventDefault(); send(); }}>
            <label>
              Project folder
              <input value={path} onChange={(event) => setFolder(event.target.value)} placeholder="~/code/my-project" autoComplete="off" autoCapitalize="off" spellCheck={false} readOnly={busy} />
            </label>
          </form>
        ),
        go: { label: fail ? 'try again' : 'add this folder', busy: 'adding…', press: send, off: !path.trim() },
        side: project.status === 'none' ? later : <button className="setup-plain" onClick={() => visit(added ? 'try' : 'project')}>back</button>,
        title: fail ? 'That folder wasn’t added.' : 'Which project?',
        body: fail ? problem : (
          <>
            {reach}
            <p>Type the folder of a project that uses Git. In a terminal, <code>pwd</code> shows the folder you’re in.</p>
          </>
        ),
      };
    }
    const other = (
      <SetupPad key="other" title={added ? '+ another project' : 'choose another folder'} size="setup-full" onPress={() => { setFail(null); setFolder(''); }} />
    );
    const card = (words, now) => [
      <SetupPad key="project" title={project.name || 'This project'} note={<code>{project.path}</code>} size="setup-full setup-tall" topics={colors.project} look={now} state={words} />,
      other,
    ];
    if (project.status === 'problem')
      return {
        pads: card('can’t be read', 'unlit'), go: { label: 'try again', press: load }, side: later,
        title: 'vbear can’t read this project.', body: <pre className="setup-problem">{project.problem}</pre>,
      };
    if (pinned)
      return {
        pads: card(<><Tick />keeps version {project.version}</>, 'lit'), go: { label: 'next', calm: true, press: () => skip('project') },
        title: project.name + ' keeps its own version.',
        body: <p>This project is pinned to harness version {project.version}, so agents there use that one. Setup leaves it as it is.</p>,
      };
    return {
      pads: card(added ? <><Tick />added</> : 'you opened vbear here', look('project', 0)),
      go: added ? next : { label: fail ? 'try again' : 'add ' + project.name, busy: 'adding…', press: () => add() },
      side: later,
      title: fail ? project.name + ' wasn’t added.' : added ? project.name + ' is added.' : 'Add this project.',
      body: fail ? problem : <>{reach}<p>No file in the project changes.</p></>,
    };
  }

  function tryView() {
    const { harness, project } = state;
    const list = tool === 'both' ? ['claude', 'codex'] : [tool];
    const other = tool === 'claude' ? 'codex' : tool === 'codex' ? 'claude' : '';
    const added = projectAdded(project);
    const named = usesCodex(tool) && project.name;
    const size = list.length === 1 && !named ? 'setup-tall' : '';
    const where = !usesCodex(tool) ? 'any project' : added ? project.name : 'a project you’ve added';
    return {
      pads: [
        <SetupPad key="rules" title={harness.name} note={summary} size={size} topics={colors.rules} look="lit" state={<><Tick />version {harness.version}</>} />,
        ...list.map((command) => (
          <SetupPad key={command} title={toolNames[command]} note={command === 'claude' ? 'Works in every folder.' : 'Works in projects you add.'} size={size} topics={colors[command]} look="lit" state={<><Tick />connected</>} />
        )),
        named && <SetupPad key="project" title={project.name} topics={colors.project} look={added ? 'lit' : 'unlit'} state={added ? <><Tick />added</> : project.status === 'pinned' ? 'keeps version ' + project.version : 'not added'} />,
        (list.length + 1 + (named ? 1 : 0)) % 2 === 1 && <div key="hole" className="setup-hole" />,
        other ? (
          <SetupPad
            key="also" title={'also use ' + toolNames[other] + '?'} note={agentIn(state, other).found ? 'It gets the same rules.' : 'It wasn’t found on this computer.'} size="setup-full"
            onPress={() => {
              if (agentIn(state, other).found) return pick('both');
              setAsking(other);
              visit('tool');
            }}
          />
        ) : (
          <SetupPad key="another" title="+ another project" size="setup-full" onPress={() => { visit('project'); setFolder(''); }} />
        ),
      ],
      go: finished ? { label: 'open my harness', calm: true, press: onClose } : { label: 'copy the question', press: copy },
      title: 'Now ask ' + (tool === 'both' ? 'either one' : toolNames[tool]) + '.',
      body: (
        <>
          <p>Open a new chat in {where} and paste this:</p>
          <div className="setup-ask">
            <span className="setup-question">{question}</span>
            {copied && <small>{copied}</small>}
          </div>
          <p>If it answers “{harness.name} {harness.version}”, you’re done.</p>
        </>
      ),
    };
  }

  const summary = primary && count(primary.file_count, 'file') + (primary.skill_count ? ', including ' + count(primary.skill_count, 'skill') : '');
  const views = { tool: toolView, rules: rulesView, project: projectView, try: tryView };
  const view = !state
    ? { pads: null, title: fail ? 'Setup didn’t open.' : 'Looking for your tools…', body: problem, go: fail && { label: 'try again', press: load } }
    : (views[at] ?? (() => agentView(at)))();
  const { go } = view;
  const labels = { tool: 'your tool', rules: 'your rules', connect: 'connect', claude: 'Claude Code', codex: 'Codex', project: 'this project', try: 'try it' };
  const railLabel = (id, current) =>
    id === 'tool' && tool && !current ? (tool === 'both' ? 'both' : toolNames[tool]) : toolNames[id] && tool !== 'both' ? 'connect' : labels[id];
  const part = steps.filter(done).length / steps.length;

  return (
    <div className="setup" ref={page}>
      <header className="setup-head">
        <Brand />
        <span>set up</span>
        <button className="setup-plain" disabled={busy} onClick={onClose}>{state?.harness ? 'close setup' : 'skip setup'}</button>
      </header>
      <main id="main-content" tabIndex={-1} className="setup-main">
        <nav className="setup-rail" aria-label="Setup steps">
          {steps.map((id, i) => {
            const current = id === at;
            const ready = done(id);
            return (
              <button
                key={id} className={'setup-pad setup-' + (current ? 'current' : ready ? 'lit' : 'unlit')} style={tint(colors[id === 'tool' ? tool : id], id)}
                disabled={!current && (!ready || busy)} aria-current={current ? 'step' : undefined}
                aria-label={'Step ' + (i + 1) + ', ' + railLabel(id, current) + (ready ? ', done' : '')} onClick={() => !current && visit(id)}
              >
                <span className="setup-number">{i + 1}{ready && <Tick />}</span>
                <span className="setup-label">{railLabel(id, current)}</span>
              </button>
            );
          })}
        </nav>
        <section className="wb-screen setup-screen" aria-label="Screen">
          <div className="setup-bar">
            <Digit value={steps.indexOf(at) + 1} />
            <span>{tool ? 'of ' + steps.length : 'pick one to start'}</span>
            <Griffin part={part} />
          </div>
          <div className="setup-read" role="status">
            <h1>{view.title}</h1>
            {view.body}
          </div>
          <div className="setup-foot"><Griffin part={part} /></div>
        </section>
        <div className="setup-stage">{view.pads}</div>
        {go && (
          <div className="setup-go">
            <button
              className={'setup-pad setup-' + (busy || go.off ? 'unlit' : go.calm ? 'current' : 'press')} aria-disabled={busy || go.off || undefined}
              onClick={() => !busy && !go.off && go.press()}
            >
              {busy ? go.busy : go.label}
            </button>
            {!busy && view.side}
          </div>
        )}
      </main>
    </div>
  );
}
