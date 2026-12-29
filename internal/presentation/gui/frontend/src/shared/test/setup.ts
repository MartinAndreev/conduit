import '@testing-library/jest-dom/vitest';

// jsdom has no ResizeObserver, and Radix measures popovers and form controls with it.
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
};

// jsdom has no text layout, and CodeMirror measures its lines with it.
Range.prototype.getClientRects ??= () => [] as unknown as DOMRectList;
