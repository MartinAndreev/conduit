// How a Diagram is zoomed and moved. Pure.

export interface View {
  x: number;
  y: number;
  scale: number;
}

export interface Size {
  width: number;
  height: number;
}

export const MIN_SCALE = 0.05;
export const MAX_SCALE = 2;
/** The space around the diagram when it fits the view. */
const EDGE = 16;
/** This much of the diagram stays in sight. */
const KEPT = 48;

const within = (value: number, low: number, high: number) => Math.max(low, Math.min(high, value));

export function fitView(content: Size, box: Size): View {
  const scale = within(
    Math.min((box.width - EDGE * 2) / (content.width || 1), (box.height - EDGE * 2) / (content.height || 1), 1),
    MIN_SCALE,
    MAX_SCALE,
  );
  return { scale, x: (box.width - content.width * scale) / 2, y: (box.height - content.height * scale) / 2 };
}

/** Changes the scale so that the point under `at` stays there. */
export function zoomView(view: View, factor: number, at: { x: number; y: number }): View {
  const scale = within(view.scale * factor, MIN_SCALE, MAX_SCALE);
  const ratio = scale / view.scale;
  return { scale, x: at.x - (at.x - view.x) * ratio, y: at.y - (at.y - view.y) * ratio };
}

export function keptInSight(view: View, content: Size, box: Size): View {
  return {
    scale: view.scale,
    x: within(view.x, KEPT - content.width * view.scale, box.width - KEPT),
    y: within(view.y, KEPT - content.height * view.scale, box.height - KEPT),
  };
}

/** Moves the view by a wheel, only as far as there is more to see, so that the page can scroll on. */
export function scrollView(view: View, dx: number, dy: number, content: Size, box: Size): View {
  const step = (at: number, by: number, length: number, room: number) => {
    const low = Math.min(at, room - EDGE - length);
    const high = Math.max(at, EDGE);
    return length + EDGE * 2 <= room ? at : within(at - by, low, high);
  };
  return {
    scale: view.scale,
    x: step(view.x, dx, content.width * view.scale, box.width),
    y: step(view.y, dy, content.height * view.scale, box.height),
  };
}
