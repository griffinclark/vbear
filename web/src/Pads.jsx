import { createContext, Fragment, useContext, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { BookOpen, Bot, Box, Braces, Files, Layers, Plus, ScrollText, Search, Terminal } from 'lucide-react';
import { padAngle, padColors } from './lib/pads';
import { topicNames } from './lib/topics';
import { groupOrder } from './lib/workbenchFiles';
import './pads.css';

const icons = {
  Instructions: ScrollText,
  Context: Layers,
  Skills: Box,
  Guides: BookOpen,
  Tools: Terminal,
  'Managed subagents': Bot,
  Configuration: Braces,
  'Other files': Files,
};
/** A pad's own colors, from its topics and its path. */
export const paint = (path, topics) => {
  const [from, to] = padColors(topics);
  return { '--from': from, '--to': to, '--angle': path === undefined ? '135deg' : padAngle(path) + 'deg' };
};

/** Where the page header keeps the tools that belong to the open files. */
export const HeaderSlot = createContext(null);

/** `reading` makes room on a phone while a file has the whole screen. */
export function FileTools({ label, filters, finder, onFirst, onNew, hidden, reading }) {
  const slot = useContext(HeaderSlot);
  const tools = (
    <div className={'wb-tools' + (reading ? ' wb-tools-reading' : '')} hidden={hidden}>
      <label className="wb-find">
        <Search size={16} />
        <input
          ref={finder}
          aria-label={label}
          placeholder={label}
          value={filters.query}
          onChange={(event) => filters.setQuery(event.target.value)}
          onKeyDown={(event) => {
            if (event.nativeEvent.isComposing || !filters.query) return;
            if (event.key === 'Enter' && filters.query.trim()) onFirst();
            if (event.key === 'Escape') filters.setQuery('');
          }}
        />
      </label>
      {onNew && (
        <button type="button" className="wb-new" onClick={onNew}>
          <Plus size={16} />
          New file
        </button>
      )}
    </div>
  );
  return slot ? createPortal(tools, slot) : tools;
}

/** The search, topic and type that light matching pads. They combine. */
export function usePadFilters() {
  const [query, setQuery] = useState('');
  const [topic, setTopic] = useState('');
  const [type, setType] = useState('');
  return {
    query,
    topic,
    type,
    active: Boolean(query.trim() || topic || type),
    setQuery,
    pickTopic: (name) => setTopic((old) => (old === name ? '' : name)),
    pickType: (name) => setType((old) => (old === name ? '' : name)),
    clear() {
      setQuery('');
      setTopic('');
      setType('');
    },
  };
}

function showPicked(row) {
  const picked = row?.querySelector('[aria-pressed="true"]');
  if (picked && row.scrollWidth > row.clientWidth)
    row.scrollLeft = picked.offsetLeft - row.offsetLeft - (row.clientWidth - picked.offsetWidth) / 2;
}

// Pads keep their place, so the ones that matter may be scrolled away.
function showOneOf(grid, wanted) {
  const box = grid.getBoundingClientRect();
  const found = [...grid.querySelectorAll(wanted)].map((pad) => pad.getBoundingClientRect());
  if (found.length && !found.some((pad) => pad.top >= box.top && pad.bottom <= box.bottom))
    grid.scrollTop += found[0].top - box.top - 12;
}

/**
 * Filters around the pads. `quiet` hides the filters but keeps their space, so
 * pads never move. A new `current` file scrolls its pad into view.
 */
export function PadBoard({ filters, types, status, current, quiet = false, children }) {
  const grid = useRef(null);
  const topicRow = useRef(null);
  const typeRow = useRef(null);
  const key = JSON.stringify([filters.query.trim(), filters.topic, filters.type]);
  const seen = useRef(key);
  useEffect(() => {
    if (seen.current === key) return;
    seen.current = key;
    if (!filters.active) return;
    showPicked(topicRow.current);
    showPicked(typeRow.current);
    if (grid.current.querySelector('.pad-best')) showOneOf(grid.current, '.pad-best');
    else showOneOf(grid.current, '.pad:not(.pad-unlit)');
  }, [key]);
  useEffect(() => showOneOf(grid.current, '.pad[aria-current]'), [current]);
  useEffect(() => {
    if (quiet) showOneOf(grid.current, '.pad:not(.pad-unlit)');
  }, [quiet]);
  return (
    <div className={'wb-board' + (quiet ? ' wb-board-quiet' : '')}>
      <div className={'wb-found' + (status.none ? ' wb-found-none' : '')}>
        <span role="status">{filters.active && !quiet ? status.text : ''}</span>
        {filters.active && !quiet && (
          <button
            type="button"
            onClick={() => {
              filters.clear();
              grid.current.focus({ preventScroll: true });
            }}
          >
            Show all
          </button>
        )}
      </div>
      <div className="wb-topics" role="group" aria-label="Show files about" ref={topicRow}>
        {topicNames.map((name) => (
          <button
            type="button"
            key={name}
            aria-pressed={filters.topic === name}
            style={paint(undefined, [name])}
            onClick={() => filters.pickTopic(name)}
          >
            <i aria-hidden="true" />
            {name}
          </button>
        ))}
      </div>
      <div className="wb-types" role="group" aria-label="Show file types" ref={typeRow}>
        {groupOrder
          .filter((group) => types.has(group))
          .map((group) => {
            const Icon = icons[group];
            return (
              <button
                type="button"
                key={group}
                aria-pressed={filters.type === group}
                onClick={() => filters.pickType(group)}
              >
                <Icon size={20} strokeWidth={1.6} />
                {group}
              </button>
            );
          })}
      </div>
      <div className="wb-grid" ref={grid} tabIndex={-1}>
        {children}
      </div>
    </div>
  );
}

// File names break after _ or a dot, never inside a word or before the extension.
function PadTitle({ children: title }) {
  const parts = title.split(/(?<=[_.])(?=\S*\.\w+$)/);
  return parts.map((part, i) => (
    <Fragment key={i}>
      {i > 0 && <wbr />}
      {part}
    </Fragment>
  ));
}

/**
 * One pad per file. `stateOf` says whether a pad is lit, whether Enter opens it
 * from the search, and which supporting file it opens instead of its own.
 */
export function Pads({ pads, about, stateOf, isChanged, isNew, selected, disabled, onSelect }) {
  return (
    <ul className="pads">
      {pads.map((pad) => {
        const { file, parts } = pad;
        const { lit, skip, best, part } = stateOf(pad);
        const topics = about?.get(file.path) || [];
        const edited = isChanged(file.path) || parts.some((item) => isChanged(item.path));
        const current = file.path === selected || parts.some((item) => item.path === selected);
        const target = (part || file).path;
        return (
          <li key={file.path}>
            <button
              type="button"
              className={'pad' + (edited ? ' pad-edited' : '') + (lit ? '' : ' pad-unlit') + (best ? ' pad-best' : '')}
              style={paint(file.path, topics)}
              title={target + (topics.length ? '\nAbout ' + topics.join(' and ') : '')}
              aria-current={current ? 'page' : undefined}
              tabIndex={skip ? -1 : undefined}
              disabled={disabled}
              onClick={() => onSelect(target)}
            >
              <span className="pad-title">
                {file.replaced_by ? <s>{file.title}</s> : <PadTitle>{file.title}</PadTitle>}
              </span>
              {part ? (
                <small>
                  In <span className="name">{part.path.split('/').at(-1)}</span>
                </small>
              ) : edited ? (
                <small>{isNew(file.path) ? 'New' : 'Edited'}</small>
              ) : file.replaced_by ? (
                <small>
                  Replaced<span className="sr"> by {file.replaced_by}</span>
                </small>
              ) : (
                file.origin && (
                  <small>
                    {file.origin.includes('.') ? (
                      <>
                        <span className="sr">From </span>
                        <span className="name">{file.origin}</span>
                      </>
                    ) : (
                      'From ' + file.origin
                    )}
                  </small>
                )
              )}
            </button>
          </li>
        );
      })}
    </ul>
  );
}

/** What the filters found. `reading` says that some files have not been searched yet. */
export function foundFiles(count, none, reading) {
  if (count) return { text: count + (count === 1 ? ' file' : ' files') };
  return none && !reading ? { text: 'No files match', none: true } : { text: none ? 'Reading files…' : '' };
}
