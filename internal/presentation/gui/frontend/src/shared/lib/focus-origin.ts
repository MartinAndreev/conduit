/**
 * Finds the control that opened a dialog, so focus can go back to it.
 *
 * `document.activeElement` is not enough: WebKit (the macOS app and iOS) does not focus a button on click.
 */
const CONTROL = 'button, a[href], input, textarea, select, [role="button"], [role="menuitem"], [tabindex]';

let pressed: HTMLElement | null = null;

if (typeof document !== 'undefined') {
  document.addEventListener(
    'pointerdown',
    (event) => {
      pressed = event.target instanceof Element ? event.target.closest<HTMLElement>(CONTROL) : null;
    },
    true,
  );
  // After a key press the focused element is the right answer again.
  document.addEventListener('keydown', () => (pressed = null), true);
}

export function getFocusOrigin(): HTMLElement | null {
  if (pressed?.isConnected) return pressed;
  const active = document.activeElement;
  return active instanceof HTMLElement && active !== document.body ? active : null;
}
