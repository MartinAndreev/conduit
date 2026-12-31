import { useEffect, useRef, useState } from 'react';
import { cn } from '@/shared/lib/utils';

export interface RenameFieldProps {
  name: string;
  /** Leaves the extension out of the selection, so typing keeps it. */
  keepExtension?: boolean;
  /** With `false` nothing was renamed and the field stays open. */
  onRename: (name: string) => Promise<boolean>;
  /** `byKey` is false when the user went elsewhere. */
  onClose: (byKey: boolean) => void;
}

/** A field in place of a name. Enter renames, Escape or a click elsewhere cancels. */
export function RenameField({ name, keepExtension, onRename, onClose }: RenameFieldProps) {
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
    const renamed = await onRename(next);
    setBusy(false);
    if (renamed) onClose(true);
    else input.current?.focus();
  };

  return (
    <input
      ref={input}
      value={value}
      readOnly={busy}
      aria-busy={busy || undefined}
      aria-label={`New name of ${name}`}
      title="Enter to rename, Esc to cancel"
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
