import { useEffect, useRef, useState } from 'react';
import { cn } from '@/shared/lib/utils';

export interface NameFieldProps {
  /** The name now, or empty for something new. */
  name: string;
  label: string;
  /** Leaves the extension out of the selection, so typing keeps it. */
  keepExtension?: boolean;
  /** With `false` the name was not taken and the field stays open. */
  onSubmit: (name: string) => Promise<boolean>;
  /** `byKey` is false when the user went elsewhere. */
  onClose: (byKey: boolean) => void;
}

/** A field in place of a name. Enter takes the name, Escape or a click elsewhere cancels. */
export function NameField({ name, label, keepExtension, onSubmit, onClose }: NameFieldProps) {
  const [value, setValue] = useState(name);
  const [busy, setBusy] = useState(false);
  const input = useRef<HTMLInputElement>(null);

  useEffect(() => {
    const dot = keepExtension ? name.lastIndexOf('.') : -1;
    input.current?.focus();
    input.current?.setSelectionRange(0, dot > 0 ? dot : name.length);
  }, [name, keepExtension]);

  const submit = async () => {
    const next = value.trim();
    if (!next || next === name) return onClose(true);
    setBusy(true);
    const taken = await onSubmit(next);
    setBusy(false);
    if (taken) onClose(true);
    else input.current?.focus();
  };

  return (
    <input
      ref={input}
      value={value}
      readOnly={busy}
      aria-busy={busy || undefined}
      aria-label={label}
      title={`Enter to ${name ? 'rename' : 'create'}, Esc to cancel`}
      spellCheck={false}
      autoCapitalize="off"
      autoCorrect="off"
      onChange={(event) => setValue(event.target.value)}
      onClick={(event) => event.stopPropagation()}
      onKeyDown={(event) => {
        event.stopPropagation();
        if (event.nativeEvent.isComposing || busy) return;
        if (event.key === 'Enter') void submit();
        else if (event.key === 'Escape') onClose(true);
        else return;
        event.preventDefault();
      }}
      // Another window in front also takes the focus, but then the field is still the active element.
      onBlur={() => !busy && document.activeElement !== input.current && onClose(false)}
      className={cn(
        '-my-px min-w-0 flex-1 rounded border border-primary bg-background px-1 font-normal text-foreground outline-none',
        busy && 'opacity-60',
      )}
    />
  );
}
