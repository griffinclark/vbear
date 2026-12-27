import { useEffect, useMemo, useState } from 'react';
import { Brand } from './Brand';
import { Workspace } from './Workspace';
import { createLibraryClient, detectLocalRuntime } from './lib/harness';

export default function App() {
  const client = useMemo(createLibraryClient, []);
  const [connected, setConnected] = useState(null);
  useEffect(() => {
    let active = true;
    detectLocalRuntime().then((value) => { if (active) setConnected(value); });
    return () => { active = false; };
  }, []);
  if (connected) return <Workspace client={client} />;
  return <main id="main-content" className="bench-body">
    <Brand />
    {connected === null ? <p role="status">Opening your harness…</p> : <>
      <h1>Open your harness editor</h1>
      <p>Run <code>vbear harness ui</code> in a terminal to open the editor on this computer.</p>
    </>}
  </main>;
}
