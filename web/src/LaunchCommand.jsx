import { useState } from 'react';
import { Copy, Terminal } from 'lucide-react';

function shellArgument(value) {
  if (/^[A-Za-z0-9_./:@%-]+$/.test(value)) return value;
  return "'" + value.replaceAll("'", "'\\''") + "'";
}

function CopyCommand({ command }) {
  const [feedback, setFeedback] = useState('');
  async function copy() {
    try {
      await navigator.clipboard.writeText(command);
      setFeedback('Command copied.');
    } catch {
      setFeedback('Select and copy the command text manually.');
    }
  }
  return <div className="copy-command">
    <pre tabIndex={0}>{command}</pre>
    <button type="button" onClick={copy}><Copy size={14} />Copy command</button>
    {feedback && <span role="status">{feedback}</span>}
  </div>;
}

function AgentChoice({ value, onChange }) {
  return <label className="agent-choice">Coding agent<select value={value} onChange={(event) => onChange(event.target.value)}>
    <option value="codex">Codex</option><option value="claude">Claude</option>
  </select></label>;
}

export function LaunchCommand({ path }) {
  const [agent, setAgent] = useState('codex');
  const command = 'vbear harness run ' + shellArgument(path) + ' ' + agent;
  return <details className="launch-command"><summary><Terminal size={14} />Run agent</summary>
    <div><AgentChoice value={agent} onChange={setAgent} /><CopyCommand key={command} command={command} /></div>
  </details>;
}
