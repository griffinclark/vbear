import { useLayoutEffect, useRef } from 'react';
import { X } from 'lucide-react';

export function Dialog({ title, children, onClose }) {
  const ref = useRef(null);
  // Closing it while it is still in the page gives focus back to the button that opened it.
  useLayoutEffect(() => {
    const el = ref.current;
    el.showModal();
    return () => { if (el.open) el.close(); };
  }, []);
  return <dialog ref={ref} aria-labelledby="dialog-title" onCancel={(event) => { event.preventDefault(); onClose(); }}>
    <div className="dialog-head"><h2 id="dialog-title">{title}</h2><button className="icon-only" aria-label="Close dialog" onClick={onClose}><X size={18} /></button></div>
    {children}
  </dialog>;
}
