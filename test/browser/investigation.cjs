// Run against a loopback Snugbox dashboard with --sample. The optional output
// folder holds screenshots and a silent, locally recorded product walkthrough.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { chromium } = require(process.env.PLAYWRIGHT_PATH || "playwright");

async function main() {
  const base = process.argv[2] || "http://127.0.0.1:24791/";
  assert.equal(new URL(base).hostname, "127.0.0.1");
  const output = process.argv[3];
  if (output) fs.mkdirSync(output, { recursive: true });
  const browser = await chromium.launch({
    headless: true,
    executablePath: process.env.CHROME_PATH || undefined,
    args: [
      "--disable-background-networking",
      "--disable-component-update",
      "--disable-sync",
    ],
  });
  const failures = [];
  try {
    const context = await browser.newContext({
      viewport: { width: 1440, height: 1000 },
      reducedMotion: "reduce",
      acceptDownloads: true,
    });
    await context.route("**/*", (route) => {
      const url = route.request().url();
      if (
        !url.startsWith(base) &&
        !url.startsWith("blob:") &&
        !url.startsWith("data:")
      ) {
        failures.push("External request " + url);
        return route.abort();
      }
      return route.continue();
    });
    const page = await context.newPage();
    page.on("pageerror", (e) => failures.push(e.message));
    page.on("console", (m) => {
      if (m.type() === "error") failures.push(m.text());
    });
    const ready = () => page.locator("#view[aria-busy=false]").waitFor();
    async function go(query) {
      await page.goto(base + query);
      await ready();
    }
    await go("");
    await page
      .getByRole("heading", { name: "Can this server use a smaller plan?" })
      .waitFor();
    const cli = await page.evaluate(async () =>
      (await fetch("./sample/audit.json")).json(),
    );
    const goGiB = (n) =>
      (n / 2 ** 30).toLocaleString("en-US", { maximumFractionDigits: 2 }) +
      " GiB";
    await page.getByRole("link", { name: /Observed window 14 days / }).waitFor();
    assert(
      (await page.locator("#view").innerText()).includes(
        goGiB(cli.estimate.snug_bytes),
      ),
    );
    await page
      .getByRole("link", { name: "Sizing evidence", exact: true })
      .click();
    await ready();
    assert(
      (await page.locator("#view").innerText()).includes(
        cli.estimate.snug_bytes.toLocaleString("en-US") + " bytes",
      ),
    );
    await go("?view=overview&audit=blocked");
    await page
      .getByRole("link", { name: "Review the triggering evidence" })
      .click();
    await page.getByRole("heading", { name: "Pressure guards" }).waitFor();
    assert((await page.locator("#view").innerText()).includes("1 / 0"));
    await go("?view=timeline&period=peak");
    assert((await page.locator("#view").innerText()).includes("700 MiB"));
    await page.getByRole("link", { name: "app", exact: true }).click();
    await ready();
    assert((await page.locator("#view").innerText()).includes("600 MiB"));
    const deep = page.url();
    await page.reload();
    await ready();
    assert.equal(page.url(), deep);
    await page.goBack();
    await ready();
    assert(!new URL(page.url()).searchParams.has("work"));
    await go("?view=timeline&period=backup&compare=1");
    assert((await page.locator("#view").innerText()).includes("Prior window"));
    await go("?view=candidate");
    const fixture = await page.evaluate(async () =>
      (await fetch("./sample/backup_shortfall.json")).json(),
    );
    assert.equal(fixture.worst_margin_bytes, -256 * 2 ** 20);
    await page.getByRole("heading", { name: "Candidate ruled out" }).waitFor();
    for (const value of ["3,072 MiB", "3,584 MiB", "-256 MiB", "3,840 MiB"])
      assert((await page.locator("#view").innerText()).includes(value), value);
    for (const kind of ["JSON", "Markdown"]) {
      const [download] = await Promise.all([
        page.waitForEvent("download"),
        page.getByRole("button", { name: "Download " + kind }).click(),
      ]);
      const body = fs.readFileSync(await download.path(), "utf8");
      if (kind === "JSON") assert.deepEqual(JSON.parse(body), fixture);
      else assert(body.includes("-256.00 MiB"));
    }
    await page.evaluate(() => scrollTo(0, 0));
    if (output)
      await page.screenshot({
        path: path.join(output, "candidate-desktop.png"),
      });
    await page.getByRole("link", { name: "Inspect deciding interval" }).click();
    await ready();
    assert(
      (await page.locator("#view").innerText()).includes(
        "Workloads at the selection",
      ),
    );
    await page.evaluate(() => scrollTo(0, 0));
    if (output)
      await page.screenshot({
        path: path.join(output, "interval-desktop.png"),
      });
    await go("?view=candidate&case=coarse_shortfall");
    await page.getByRole("link", {name:"Inspect deciding interval"}).click();
    await ready();
    assert((await page.locator("#view").innerText()).includes("Simultaneous contributions are unavailable"));
    await go("?view=fixes");
    await page.getByText(/Automatically rolled back/).click();
    assert((await page.locator("#view").innerText()).includes("268435456"));
    await go("?view=candidate&case=backup_unobserved");
    await page
      .getByRole("heading", { name: "More observation needed" })
      .waitFor();
    await page.setViewportSize({ width: 390, height: 844 });
    await go("?view=candidate");
    assert(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth,
      ),
    );
    if (output)
      await page.screenshot({
        path: path.join(output, "candidate-mobile.png"),
      });
    await page.keyboard.press("Tab");
    assert(await page.evaluate(() => document.activeElement !== document.body));
    for (const name of [
      "overview",
      "sizing",
      "timeline",
      "flow",
      "plans",
      "fixes",
    ]) {
      await go("?view=" + name);
      assert(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
        name,
      );
    }
    await context.close();
    if (output) {
      const recording = await browser.newContext({
        viewport: { width: 1280, height: 800 },
        recordVideo: { dir: output, size: { width: 1280, height: 800 } },
        reducedMotion: "reduce",
      });
      await recording.route("**/*", (r) =>
        r.request().url().startsWith(base) ? r.continue() : r.abort(),
      );
      const p = await recording.newPage(),
        pause = (ms) => p.waitForTimeout(ms);
      await p.goto(base);
      await p.getByRole("link", { name: "Open candidate check" }).waitFor();
      await pause(1300);
      await p.getByRole("link", { name: "Open candidate check" }).click();
      await p.getByRole("heading", { name: "Candidate ruled out" }).waitFor();
      await pause(2400);
      await p.getByRole("link", { name: "Inspect deciding interval" }).click();
      await p.getByRole("heading", { name: "Memory timeline" }).waitFor();
      await pause(2000);
      await p
        .getByRole("heading", { name: "Workloads at the selection" })
        .scrollIntoViewIfNeeded();
      await pause(1500);
      const video = p.video();
      await recording.close();
      await video.saveAs(path.join(output, "backup-walkthrough.webm"));
      await video.delete();
    }
    assert.deepEqual(failures, []);
    console.log(
      "PASS sizing and blocked paths, UTC selections, back and refresh, redacted exports, mobile overflow, keyboard, zero external requests.",
    );
  } finally {
    await browser.close();
  }
}
main().catch((e) => {
  console.error(e);
  process.exitCode = 1;
});
