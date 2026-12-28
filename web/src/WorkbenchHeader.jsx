import { useState } from 'react';
import { BookOpen, Check, ChevronDown, FolderGit2, Package, Plus, X } from 'lucide-react';
import { Brand } from './Brand';
import { Dialog } from './Dialog';

export function WorkbenchHeader({
  scope,
  repositories,
  repository,
  disabled,
  onPrimary,
  onRepository,
  onAddRepository,
  toolsRef,
  children,
  options,
  title,
  onClose,
  closing = true,
}) {
  const [menu, setMenu] = useState('');
  function choose(action) {
    setMenu('');
    action();
  }
  const name =
    scope === 'repository'
      ? repository?.name || 'Repository extension'
      : scope === 'edition'
        ? 'Release files'
        : scope === 'history'
          ? 'Version history'
          : scope === 'installations'
            ? 'Installed releases'
            : 'Primary harness';
  if (scope === 'skill')
    return (
      <header className="workbench-head">
        <Brand />
        <h1 className="scope-title">
          <Package size={16} aria-hidden="true" />
          <span>{title}</span>
        </h1>
        <div className="workbench-actions">
          {onClose && (
            <button type="button" className="wb-key" disabled={!closing} onClick={onClose}>
              <X size={16} aria-hidden="true" />
              Close
            </button>
          )}
        </div>
      </header>
    );
  const Icon = scope === 'repository' ? FolderGit2 : BookOpen;
  return (
    <header className="workbench-head">
      <Brand />
      <h1>
        <button
          className="scope-button"
          aria-label={'Choose scope: ' + name}
          disabled={disabled}
          onClick={() => setMenu('scope')}
        >
          <Icon size={16} />
          <span className={scope === 'repository' ? 'name' : undefined}>{name}</span>
          <ChevronDown size={14} />
        </button>
      </h1>
      <div className="workbench-tools" ref={toolsRef} />
      <div className="workbench-actions">
        <button
          className="workbench-options"
          aria-label="Workbench options"
          disabled={disabled}
          onClick={() => setMenu('options')}
        >
          Options
          <ChevronDown size={14} />
        </button>
        {children}
      </div>
      {menu === 'scope' && (
        <Dialog title="Choose scope" onClose={() => setMenu('')}>
          <div className="scope-choices">
            <button onClick={() => choose(onPrimary)}>
              <BookOpen size={17} />
              <span>Primary harness</span>
              {scope === 'primary' && <Check size={15} />}
            </button>
            <h3>Repository extensions</h3>
            {repositories.map((row) => (
              <button key={row.id} onClick={() => choose(() => onRepository(row.id))}>
                <FolderGit2 size={17} />
                <span className="name">
                  {row.name}
                  {repositories.some((other) => other.id !== row.id && other.name === row.name) && (
                    <small>{row.id}</small>
                  )}
                </span>
                {scope === 'repository' && repository?.id === row.id && <Check size={15} />}
              </button>
            ))}
            {onAddRepository && (
              <button onClick={() => choose(onAddRepository)}>
                <Plus size={16} />
                Add repository
              </button>
            )}
          </div>
        </Dialog>
      )}
      {menu === 'options' && (
        <Dialog title="Workbench options" onClose={() => setMenu('')}>
          <div className="workbench-menu">{options(() => setMenu(''))}</div>
        </Dialog>
      )}
    </header>
  );
}
