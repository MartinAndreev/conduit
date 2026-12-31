import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

export const project = { name: "storefront-api", thread: "Prices in the cart" };

/** Opens a file with ⌘P. */
async function openFile({ page, sleep }, name, delay = 0) {
  await page.keyboard.press("Meta+p");
  await sleep(delay ? 700 : 300);
  await page.keyboard.type(name, { delay });
  await sleep(delay ? 900 : 500);
  await page.keyboard.press("Enter");
  await page.locator(".cm-content").waitFor();
  await sleep(delay ? 1500 : 900);
}

/** Only the editor, without the lists on the sides. */
const hide = async ({ page, view }) => {
  await page.getByRole("button", { name: /inspector/i }).first().click();
  await page.getByLabel("Toggle sidebar").first().click();
  await page.evaluate(() => document.activeElement?.blur());
  await page.mouse.move(view.width - 4, view.height - 4);
};

const languageServer = async (stage, file) => {
  await openFile(stage, file);
  await stage.page.getByText("Go (gopls)").first().waitFor({ timeout: 60_000 });
  await stage.sleep(2500);
};

export const clips = {
  open: {
    prepare: async (stage) => { await hide(stage); await languageServer(stage, "main.go"); },
    async play(stage) {
      await stage.sleep(900);
      await openFile(stage, "ship:8", 170);
      await stage.sleep(700);
      await openFile(stage, "disc", 170);
      await stage.sleep(1500);
    },
  },
  rename: {
    prepare: async (stage) => { await hide(stage); await languageServer(stage, "cart.go"); },
    async play({ page, sleep, view }) {
      await sleep(700);
      await page.locator(".cm-line", { hasText: "func Sum" }).getByText("Sum", { exact: true }).click();
      await page.mouse.move(view.width - 4, view.height - 4);
      await sleep(900);
      await page.keyboard.press("F2");
      await sleep(900);
      await page.keyboard.type("Subtotal", { delay: 130 });
      await sleep(700);
      await page.keyboard.press("Enter");
      await sleep(3200);
    },
  },
  replace: {
    prepare: async (stage) => { await hide(stage); await languageServer(stage, "payment.go"); },
    async play({ page, sleep }) {
      await sleep(700);
      await page.keyboard.press("Meta+Shift+h");
      await sleep(700);
      await page.getByLabel("Worktree search query").click();
      await page.keyboard.type("items", { delay: 130 });
      await sleep(1100);
      await page.getByLabel("Worktree replace text").click();
      await page.keyboard.type("products", { delay: 110 });
      await sleep(800);
      await page.getByRole("button", { name: "Replace All" }).click();
      await sleep(3000);
    },
  },
  conflict: {
    prepare: async (stage) => { await hide(stage); await languageServer(stage, "shipping.go"); },
    async play({ page, sleep, root }) {
      await sleep(700);
      await page.locator(".cm-line", { hasText: "5000" }).click();
      await page.keyboard.press("End");
      await page.keyboard.type(" // 50 EUR", { delay: 90 });
      // What an agent would do in the meantime.
      const file = join(root, "checkout/shipping.go");
      writeFileSync(file, readFileSync(file, "utf8").replace("return 490", "return 390"));
      await sleep(900);
      await page.keyboard.press("Meta+s");
      await sleep(2600);
      await page.getByRole("button", { name: "Reload from Disk" }).click();
      await sleep(2600);
    },
  },
};
