export const project = { name: "storefront-api", thread: "Prices in the cart" };

const row = (page, name) => page.getByRole("treeitem", { name }).first();

/** Only the file list beside the open file. */
async function showFiles({ page, sleep }) {
  await page.getByLabel("Toggle sidebar").first().click();
  if (!(await page.getByRole("tree", { name: "Project files" }).isVisible())) await page.getByRole("button", { name: /inspector/i }).first().click();
  await row(page, /^checkout/).click();
  await row(page, /^shipping.go/).click();
  await page.locator(".cm-content").waitFor();
  await sleep(1500);
}

/**
 * Puts the page in a window on a small desktop, with the menu bar and a pointer. A browser can't open the menu of
 * macOS, so this is a drawing of it with the same items as in cmd/conduit-gui/menubar.go.
 */
function drawDesktop() {
  const style = document.createElement("style");
  style.textContent = `
    html, body { background: linear-gradient(135deg, #3b2a6b, #1d2b53 55%, #14323f) !important; overflow: hidden; }
    #root { position: fixed !important; top: 58px; left: 60px; width: 860px; height: 500px; transform: scale(.86); transform-origin: 0 0;
      border-radius: 0 0 12px 12px; overflow: hidden; box-shadow: 0 24px 60px #0009; }
    .d, .d * { box-sizing: border-box; font: 13px -apple-system, sans-serif; color: #f2f2f5; }
    .d-window { transition: opacity .22s, scale .22s; transform-origin: 50% 40%; }
    .d-hidden { opacity: 0 !important; scale: .96; pointer-events: none; }
    #d-title { position: fixed; top: 34px; left: 60px; width: 739.6px; height: 24px; background: #20242e; border-radius: 10px 10px 0 0; display: flex; gap: 7px; align-items: center; padding: 0 10px; z-index: 3; }
    #d-title i { width: 11px; height: 11px; border-radius: 50%; background: #fdbc2e; } #d-title i:first-child { background: #ff5f57; } #d-title i:last-child { background: #28c840; }
    #d-bar { position: fixed; inset: 0 0 auto; height: 26px; background: #0006; z-index: 4; }
    #d-icon { position: absolute; right: 150px; top: 1px; width: 32px; height: 24px; border-radius: 5px; display: grid; place-items: center; }
    #d-icon.on { background: #ffffff38; }
    #d-menu { position: fixed; top: 30px; right: 20px; width: 214px; padding: 5px; border-radius: 9px; background: #2b2d36f2; border: 1px solid #ffffff2b; box-shadow: 0 14px 40px #000a; z-index: 5; transition: opacity .12s; }
    #d-menu p { margin: 0; padding: 4px 10px; border-radius: 5px; } #d-menu p.on { background: #3d7bf5; }
    #d-menu hr { border: 0; border-top: 1px solid #ffffff26; margin: 5px 10px; }
    #d-pointer { position: fixed; left: 0; top: 0; z-index: 9; transition: translate .7s cubic-bezier(.4,0,.2,1); translate: 480px 300px; filter: drop-shadow(0 1px 2px #000a); }`;
  document.head.append(style);
  const desktop = document.createElement("div");
  desktop.className = "d";
  desktop.innerHTML = `
    <div id="d-bar"><div id="d-icon"><svg width="18" height="18" viewBox="20 20 88 88" fill="none" stroke="#fff" stroke-width="10" stroke-linecap="round">
      <path d="M30.7 53.2A35 35 0 0 1 92 42.9"/><path d="M97.3 74.8A35 35 0 0 1 36 85.1"/><circle cx="64" cy="64" r="14" fill="#fff" stroke="none"/></svg></div></div>
    <div id="d-title" class="d-window"><i></i><i></i><i></i></div>
    <div id="d-menu" class="d-hidden"><p>Open Conduit</p><hr><p>Settings</p><p>Check for Updates…</p><hr><p>Quit Completely…</p><p>Quit</p></div>
    <svg id="d-pointer" width="20" height="24" viewBox="0 0 20 24"><path d="M2 1v18l4.6-4.3 3 7 3.2-1.4-3-6.8H16z" fill="#000" stroke="#fff" stroke-width="1.5"/></svg>`;
  document.body.append(desktop);
  document.getElementById("root").classList.add("d-window");
}

export const clips = {
  icon: {
    async prepare(stage) {
      await showFiles(stage);
      await stage.page.evaluate(drawDesktop);
      await stage.sleep(600);
    },
    async play({ page, sleep }) {
      const point = async (x, y) => {
        await page.evaluate(([x, y]) => (document.getElementById("d-pointer").style.translate = `${x}px ${y}px`), [x, y]);
        await sleep(850);
      };
      const toggle = (selector, name, on) => page.evaluate(([selector, name, on]) => document.querySelectorAll(selector).forEach((e) => e.classList.toggle(name, on)), [selector, name, on]);
      await sleep(900);
      await point(74, 45);
      await toggle(".d-window", "d-hidden", true);
      await sleep(1100);
      await point(694, 13);
      await toggle("#d-icon", "on", true);
      await toggle("#d-menu", "d-hidden", false);
      await sleep(900);
      await point(700, 46);
      await toggle("#d-menu p:first-child", "on", true);
      await sleep(700);
      await toggle("#d-menu", "d-hidden", true);
      await toggle("#d-icon, #d-menu p", "on", false);
      await toggle(".d-window", "d-hidden", false);
      await sleep(2200);
    },
  },
  rename: {
    prepare: showFiles,
    async play({ page, sleep }) {
      await row(page, /^shipping.go/).click();
      await sleep(900);
      await page.keyboard.press("F2");
      await sleep(1000);
      await page.keyboard.type("delivery", { delay: 130 });
      await sleep(700);
      await page.keyboard.press("Enter");
      await sleep(2600);
    },
  },
  create: {
    prepare: showFiles,
    async play({ page, sleep }) {
      await sleep(600);
      await row(page, /^checkout/).hover();
      await sleep(700);
      await page.getByRole("button", { name: "New file in checkout" }).click();
      await sleep(800);
      await page.keyboard.type("README.md", { delay: 120 });
      await sleep(400);
      await page.keyboard.press("Enter");
      await sleep(1700);
      await page.getByRole("button", { name: "New folder", exact: true }).click();
      await sleep(700);
      await page.keyboard.type("docs/api", { delay: 120 });
      await sleep(400);
      await page.keyboard.press("Enter");
      await sleep(2400);
    },
  },
};
