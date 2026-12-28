/** Fails when the text can't be copied. In the desktop app it works also without a click right before it. */
export async function copyText(text: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text);
  } catch (error) {
    const native = window.runtime?.ClipboardSetText;
    if (!native || !(await native(text))) throw error;
  }
}
