// Record the live output of a clean VM installation, then navigate the same
// recorded browser tab into that guest's loopback dashboard.
const fs = require("node:fs");
const path = require("node:path");
const assert = require("node:assert/strict");
const { chromium } = require(process.env.PLAYWRIGHT_PATH || "playwright");

async function main() {
  const [control, out] = process.argv.slice(2);
  const file = (name) => path.join(control, name);
  const browser = await chromium.launch({
    executablePath: process.env.CHROME_PATH,
    args: ["--disable-background-networking", "--disable-sync"],
  });
  try {
    const ctx = await browser.newContext({
      viewport: { width: 1280, height: 800 },
      recordVideo: { dir: out, size: { width: 1280, height: 800 } },
      reducedMotion: "reduce",
    });
    const page = await ctx.newPage();
    await page.route("**/*", (r) =>
      new URL(r.request().url()).hostname === "127.0.0.1"
        ? r.continue()
        : r.abort(),
    );
    await page.setContent(
      "<title>Local installation rehearsal</title><style>body{background:#17262a;color:#f6f2e7;padding:28px;font:19px system-ui}h1{font-size:27px}pre{font:16px/1.5 monospace;white-space:pre-wrap}</style><h1>Installing Snugbox on a fresh Ubuntu guest</h1><pre></pre>",
    );
    fs.writeFileSync(file("recording"), "ready");
    const deadline = Date.now() + 12 * 60 * 1000;
    while (!fs.existsSync(file("dashboard-ready"))) {
      if (Date.now() > deadline)
        throw new Error("Guest did not finish installation");
      if (fs.existsSync(file("transcript"))) {
        const body = fs
          .readFileSync(file("transcript"), "utf8")
          .replace(/#key=[0-9a-f]+/gi, "")
          .trim()
          .split("\n")
          .slice(-23)
          .join("\n");
        await page.locator("pre").evaluate((el, s) => {
          el.textContent = s;
        }, body);
      }
      await page.waitForTimeout(500);
    }
    const a = new URL(fs.readFileSync(file("address"), "utf8").trim());
    assert.equal(a.hostname, "127.0.0.1");
    await page.goto(a.href);
    await page
      .getByRole("heading", { name: "Can this server use a smaller plan?" })
      .waitFor();
    await page.waitForTimeout(1700);
    await page
      .getByRole("link", { name: "Sizing evidence", exact: true })
      .first()
      .click();
    await page.getByRole("heading", { name: "Sizing evidence" }).waitFor();
    await page.waitForTimeout(1700);
    await page
      .getByRole("link", { name: "Memory timeline", exact: true })
      .first()
      .click();
    await page
      .getByRole("heading", { name: "Workloads at the selection" })
      .waitFor();
    await page
      .getByRole("heading", { name: "Workloads at the selection" })
      .scrollIntoViewIfNeeded();
    await page.waitForTimeout(1500);
    const v = page.video();
    await ctx.close();
    await v.saveAs(path.join(out, "clean-install-to-dashboard.webm"));
    await v.delete();
    console.log(
      "PASS continuous local terminal and browser recording, native package to offline audit and live investigation",
    );
  } finally {
    await browser.close();
  }
}
main().catch((e) => {
  console.error(e.message.replace(/#key=[0-9a-f]+/gi, "#key=REDACTED"));
  process.exitCode = 1;
});
