import { useState } from 'react';
import { ArrowUpFromLine, Plus } from 'lucide-react';
import { Dialog } from './Dialog';

export function ReleaseChoice({ index, primary, busy, onSelect, onClose }) {
  const [choice, setChoice] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const base = index.primary;
  const options = index.releases.filter((item) => item.digest !== index.primary);
  const hasChoice = options.some((item) => item.digest === choice);
  const replacing = Boolean(primary);

  async function submit(event) {
    event.preventDefault();
    if (!hasChoice || saving || busy || typeof base !== 'string') return;
    setSaving(true);
    setError('');
    try {
      await onSelect(base, choice);
      onClose(true);
    } catch (cause) {
      setError(cause.message);
    } finally {
      setSaving(false);
    }
  }

  return <Dialog title={replacing ? 'Change your primary release' : 'Set your primary release'} onClose={() => { if (!saving) onClose(); }}>
    {primary && <p className="current-primary">Current release<br /><strong>{primary.name}</strong> · Version {primary.version}</p>}
    {error && <p role="alert" className="error">{error}</p>}
    {options.length ? <form className="primary-choice" onSubmit={submit}>
      <label className="field">Release
        <select autoFocus value={hasChoice ? choice : ''} disabled={saving || busy} onChange={(event) => { setChoice(event.target.value); setError(''); }}>
          <option value="">Choose a release</option>
          {options.map((item) => <option key={item.digest} value={item.digest}>{item.name} · {item.version}</option>)}
        </select>
      </label>
      <div className="form-actions">
        <button type="button" disabled={saving} onClick={() => onClose()}>Cancel</button>
        <button className="primary" disabled={busy || saving || !hasChoice || typeof base !== 'string'}>{saving ? 'Saving…' : replacing ? 'Replace current release' : 'Set as my primary'}</button>
      </div>
    </form> : <p>There are no other releases on this computer.</p>}
  </Dialog>;
}

export function PrimaryHarness({ index, busy, onCreate, onImport, onChoose }) {
  return (<section className="primary-overview primary-setup">
      <h2 tabIndex={-1}>Set up your primary harness</h2>
      <p>Your primary harness supplies the instructions and skills your coding agent uses by default.</p>
      {index.releases.length ? <button className="primary" onClick={onChoose}>Choose a release</button> : <div className="page-actions">
        <button className="primary" disabled={busy} onClick={onCreate}><Plus size={16} aria-hidden="true" />Create a harness</button>
        <button disabled={busy} onClick={onImport}><ArrowUpFromLine size={16} aria-hidden="true" />Import release</button>
      </div>}
    </section>);
}
