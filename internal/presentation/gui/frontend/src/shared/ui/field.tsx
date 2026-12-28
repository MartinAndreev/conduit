import { useId, type ReactNode } from 'react';
import { cn } from '@/shared/lib/utils';
import { FieldContext } from './field-context';

export interface FieldProps {
  label: ReactNode;
  /** One Input, Textarea, SelectTrigger, SearchableSelect, RadioGroup or CodeEditor; it finds its label by itself. */
  children: ReactNode;
  hint?: ReactNode;
  error?: ReactNode;
  optional?: boolean;
  /** At the end of the label row, like "All / None". */
  action?: ReactNode;
  /** For several controls under one label, like a list of checkboxes. */
  group?: boolean;
  id?: string;
  className?: string;
}

export function Field({ label, children, hint, error, optional, action, group = false, id, className }: FieldProps) {
  const autoId = useId();
  const controlId = id ?? autoId;
  const labelId = `${controlId}-label`;
  const hintId = `${controlId}-hint`;
  const errorId = `${controlId}-error`;
  const describedBy = [hint && hintId, error && errorId].filter(Boolean).join(' ') || undefined;

  const labelText = (
    <>
      {label}
      {optional && <span className="font-normal text-muted-foreground">(optional)</span>}
    </>
  );
  const labelClass = 'flex min-w-0 items-center gap-1 text-[11px] font-medium text-foreground/85';

  return (
    <div
      className={cn('space-y-1', className)}
      {...(group && { role: 'group', 'aria-labelledby': labelId, 'aria-describedby': describedBy })}
    >
      <div className="flex min-h-4 items-center justify-between gap-2">
        {group ? (
          <span id={labelId} className={labelClass}>
            {labelText}
          </span>
        ) : (
          <label
            id={labelId}
            htmlFor={controlId}
            // A code editor is not a form element, so the browser does not focus it by itself.
            onClick={(event) => !event.currentTarget.control && document.getElementById(controlId)?.focus()}
            className={labelClass}
          >
            {labelText}
          </label>
        )}
        {action}
      </div>
      <FieldContext.Provider value={group ? null : { controlId, labelId, describedBy, invalid: Boolean(error) }}>
        {children}
      </FieldContext.Provider>
      {hint && (
        <p id={hintId} className="text-[10.5px] text-muted-foreground">
          {hint}
        </p>
      )}
      {error && (
        <p id={errorId} role="alert" className="text-[10.5px] text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
