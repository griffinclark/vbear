import { useEffect, useMemo, useRef, useState } from 'react';
import { ChevronLeft } from 'lucide-react';
import { showReader } from './WorkbenchFiles';
import { padList } from './lib/pads';
import { oneColumn } from './lib/places';
import { isSkillSource } from './lib/skills';
import { fileInfo } from './lib/workbenchFiles';
import './version-history.css';

const unreadable = { unknown: true, files: [] };
const format = (date, options) =>
  new Intl.DateTimeFormat(undefined, {
    ...options,
    ...(date.getFullYear() === new Date().getFullYear() ? {} : { year: 'numeric' }),
  }).format(date);

/** The files a version changed. A skill comes before the files that support it. */
function describeChanges({ changes }) {
  const files = changes.filter((file) => !isSkillSource(file.path)).map((file) => fileInfo(file));
  const pads = padList(files);
  return [...pads.map((pad) => pad.file), ...pads.flatMap((pad) => pad.parts)];
}

function summary(version) {
  if (!version) return '';
  if (version.first) return 'First version';
  if (version.unknown) return 'Can’t be read';
  const { files } = version;
  if (!files.length) return 'No files changed';
  return files[0].title + (files.length > 1 ? ' and ' + (files.length - 1) + ' more' : '');
}

/** Every version, newest first, and what the chosen one changed. */
export function VersionHistory({ client, index, digest, onChoose, onView }) {
  const [known, setKnown] = useState(null);
  const [error, setError] = useState('');
  const [attempt, setAttempt] = useState(0);
  // On a phone, the version that someone just left is still the current one.
  const [left, setLeft] = useState('');
  const page = useRef(null);
  const { releases } = index;
  useEffect(() => {
    let active = true;
    setError('');
    client
      .history()
      .then(({ versions }) => {
        if (active) setKnown(new Map(versions.map((item) => [item.digest, { ...item, files: describeChanges(item) }])));
      })
      .catch((cause) => {
        if (active) setError(cause.message);
      });
    return () => {
      active = false;
    };
  }, [client, releases, attempt]);
  const days = useMemo(() => {
    const groups = [];
    for (const release of releases) {
      const date = new Date(release.created_at);
      const day = Number.isNaN(date.getTime()) ? '' : format(date, { month: 'short', day: 'numeric' });
      if (groups.at(-1)?.day !== day) groups.push({ day, releases: [] });
      groups.at(-1).releases.push({ ...release, date: day && date });
    }
    return groups;
  }, [releases]);
  if (!releases.length)
    return (
      <section className="bench-body">
        <h2>No versions yet</h2>
      </section>
    );
  const all = days.flatMap((group) => group.releases);
  const find = (wanted) => all.find((release) => release.digest === wanted);
  const inUse = find(index.primary);
  const chosen = find(digest) || find(left) || inUse || all[0];
  const versionOf = (release) => known && (known.get(release.digest) || unreadable);
  const version = versionOf(chosen);
  // Only a library with several harnesses has to say which one a version belongs to.
  const nameOf = (release) => (release.name === (inUse || all[0]).name ? '' : release.name);
  function choose(release) {
    setLeft('');
    onChoose(release.digest, { replace: release === chosen && !oneColumn() });
    if (oneColumn()) requestAnimationFrame(() => showReader(page.current?.querySelector('.wb-reader')));
  }
  return (
    <div className={'wb-files versions' + (find(digest) ? ' wb-files-open' : '')} ref={page}>
      <div className="wb-side">
        <h2 className="sr">Versions</h2>
        {days.map((group) => (
          <section className="version-day" key={group.releases[0].digest}>
            <h3>{group.day}</h3>
            <ol>
              {group.releases.map((release) => (
                <li key={release.digest}>
                  <button
                    type="button"
                    className={'version-row' + (release === inUse ? ' version-used' : '')}
                    aria-current={release === chosen ? 'true' : undefined}
                    onClick={() => choose(release)}
                  >
                    <span className="version-number">{release.version}</span>
                    <span className="version-what">
                      {[nameOf(release), summary(versionOf(release))].filter(Boolean).join(': ')}
                    </span>
                    {release === inUse && <span>in use</span>}
                  </button>
                </li>
              ))}
            </ol>
          </section>
        ))}
      </div>
      <section className="wb-screen wb-reader" aria-label="Version" tabIndex={-1}>
        <div className="wb-bar">
          <button
            type="button"
            className="wb-back"
            onClick={() => {
              setLeft(chosen.digest);
              onChoose('');
              requestAnimationFrame(() => page.current?.querySelector('.version-row[aria-current]')?.focus());
            }}
          >
            <ChevronLeft size={16} />
            Versions
          </button>
        </div>
        <div className="wb-page" tabIndex={-1}>
          <h2 className="doc-title">{chosen.version}</h2>
          <p className="version-when">
            {nameOf(chosen) && nameOf(chosen) + '. '}
            {chosen.date &&
              format(chosen.date, { weekday: 'long', month: 'long', day: 'numeric' }) +
                ' at ' +
                new Intl.DateTimeFormat(undefined, { timeStyle: 'short' }).format(chosen.date) +
                '.'}
            {chosen === inUse && ' In use now.'}
          </p>
          {error ? (
            <p className="wb-error" role="alert">
              {error} <button onClick={() => setAttempt((n) => n + 1)}>Retry</button>
            </p>
          ) : !version ? (
            <p role="status">Comparing versions…</p>
          ) : (
            <>
              <h3>
                {version.first || version.unknown || !version.files.length
                  ? summary(version)
                  : version.files.length + (version.files.length === 1 ? ' file changed' : ' files changed')}
              </h3>
              {version.files.length > 0 && (
                <ul className="version-files">
                  {version.files.map((file) => (
                    <li key={file.path} title={file.path}>
                      {file.how === 'removed' ? (
                        <div>
                          <span>{file.title}</span>
                          <span>removed</span>
                        </div>
                      ) : (
                        <button type="button" onClick={() => onView(chosen.digest, file.path)}>
                          <span>{file.title}</span>
                          {file.how === 'new' && <span>new</span>}
                        </button>
                      )}
                    </li>
                  ))}
                </ul>
              )}
            </>
          )}
        </div>
        <div className="wb-foot">
          <button type="button" className="wb-key" onClick={() => onView(chosen.digest)}>
            View files
          </button>
        </div>
      </section>
    </div>
  );
}
