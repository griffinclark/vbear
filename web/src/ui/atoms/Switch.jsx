import { forwardRef } from 'react';

/** On/off control that takes effect at once. `label` names what it switches. */
export const Switch = forwardRef(function Switch(
  { checked, label, busy = false, onChange, className = '', ...props },
  ref,
) {
  return (
    <button
      ref={ref}
      type="button"
      role="switch"
      className={`oc-switch ${className}`.trim()}
      aria-checked={checked}
      aria-label={label}
      aria-busy={busy || undefined}
      onClick={() => !busy && onChange(!checked)}
      {...props}
    />
  );
});
