import { writeFileSync } from "node:fs";
import { join } from "node:path";

/** Records the page while `play` runs. `list` is an input for the concat demuxer of ffmpeg. */
export async function screencast(page, { width, height, dir }, play) {
  const cdp = await page.context().newCDPSession(page);
  const frames = [];
  cdp.on("Page.screencastFrame", ({ data, metadata, sessionId }) => {
    frames.push([metadata.timestamp, data]);
    cdp.send("Page.screencastFrameAck", { sessionId }).catch(() => {});
  });
  await cdp.send("Page.startScreencast", { format: "jpeg", quality: 95, maxWidth: width, maxHeight: height });
  await play();
  await cdp.send("Page.stopScreencast");
  let text = "";
  frames.forEach(([ts, data], i) => {
    writeFileSync(join(dir, `${i}.jpg`), Buffer.from(data, "base64"));
    text += `file '${i}.jpg'\nduration ${Math.max(0.01, (frames[i + 1]?.[0] ?? ts + 2.4) - ts).toFixed(3)}\n`;
  });
  const list = join(dir, "list.txt");
  writeFileSync(list, `${text}file '${frames.length - 1}.jpg'\n`);
  return { list, last: join(dir, `${frames.length - 1}.jpg`), count: frames.length };
}
