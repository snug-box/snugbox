// The private input directory holds the printed session address and a
// same-analysis CLI audit. The VM driver stops and resumes the watcher
// in response to the two marker files written here.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { chromium } = require(process.env.PLAYWRIGHT_PATH || "playwright");

async function main() {
  const [control, out, mode] = process.argv.slice(2);
  const address = new URL(
    fs.readFileSync(path.join(control, "address"), "utf8").trim(),
  );
  assert.equal(address.hostname, "127.0.0.1");
  fs.mkdirSync(out, { recursive: true });
  const browser = await chromium.launch({
    executablePath: process.env.CHROME_PATH,
    args: [
      "--disable-background-networking",
      "--disable-component-update",
      "--disable-sync",
    ],
  });
  try {
    const ctx = await browser.newContext({
      viewport: { width: 1360, height: 900 },
      reducedMotion: "reduce",
      recordVideo:
        mode === "saved"
          ? undefined
          : { dir: out, size: { width: 1360, height: 900 } },
    });
    const errors = [];
    await ctx.route("**/*", (r) => {
      if (new URL(r.request().url()).origin === address.origin)
        return r.continue();
      errors.push("external request");
      return r.abort();
    });
    const page = await ctx.newPage();
    page.on("pageerror", (err) => errors.push(err.message));
    const ready = () => page.locator("#view[aria-busy=false]").waitFor();
    const capture = (name) =>
      page.screenshot({ path: path.join(out, name + ".png") });
    const delay = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
    async function marker(name) {
      fs.writeFileSync(path.join(control, name), "ready");
      for (let n = 0; n < 100; n++) {
        if (fs.existsSync(path.join(control, name + ".ack"))) return;
        await delay(200);
      }
      throw new Error("VM did not acknowledge " + name);
    }
    if (mode === "saved") {
      const old = JSON.parse(
        fs.readFileSync(path.join(control, "audit.json"), "utf8"),
      );
      assert.equal(old.direction, undefined);
      await page.goto(address.href);
      await page
        .getByRole("heading", { name: "Keep watching before changing plans." })
        .waitFor();
      await page
        .getByRole("link", { name: /Observed window 1 minute / })
        .waitFor();
      await page
        .getByRole("link", { name: "Sizing evidence", exact: true })
        .first()
        .click();
      await ready();
      assert(
        (await page.locator("#view").innerText()).includes(
          old.estimate.snug_bytes.toLocaleString("en-US") + " bytes",
        ),
      );
      await capture("legacy-audit");
      await ctx.close();
      assert.deepEqual(errors, []);
      console.log(
        "PASS original one-minute audit, absent newer fields and exact CLI bytes",
      );
      return;
    }
    await page.goto(address.origin);
    await page.getByRole("heading", { name: "Evidence unavailable" }).waitFor();
    await capture("session-required");
    await page.goto(address.href);
    await page.reload();
    await page
      .getByRole("heading", { name: "Can this server use a smaller plan?" })
      .waitFor();
    assert.equal(new URL(page.url()).hash, "");
    await page
      .getByRole("link", { name: "Sizing evidence", exact: true })
      .first()
      .click();
    await ready();
    const cli = JSON.parse(
      fs.readFileSync(path.join(control, "audit.json"), "utf8"),
    );
    const bytes = cli.estimate.snug_bytes.toLocaleString("en-US") + " bytes";
    assert(
      (await page.locator("#view").innerText()).includes(bytes),
      "live browser and CLI bytes differ",
    );
    await capture("live-sizing");
    await page
      .getByRole("link", { name: "Memory timeline", exact: true })
      .first()
      .click();
    await ready();
    await page
      .getByRole("heading", { name: "Workloads at the selection" })
      .waitFor();
    await capture("live-timeline");
    await marker("pause");
    await page.getByRole("button", { name: "Refresh" }).click();
    await page.getByText(/Showing the last successful reading/).waitFor();
    await capture("watcher-stalled");
    await marker("resume");
    await page.getByRole("button", { name: "Refresh" }).click();
    await ready();
    assert.equal((await page.locator("#status").innerText()).trim(), "");
    await capture("watcher-recovered");
    const empty = new URL(page.url());
    empty.search = new URLSearchParams({
      view: "timeline",
      from: "2000-01-01T00:00:00Z",
      to: "2000-01-01T00:01:00Z",
    });
    await page.goto(empty.href);
    await page
      .getByText("No samples were retained in this time range.")
      .waitFor();
    await capture("empty-history");
    const video = page.video();
    await ctx.close();
    await video.saveAs(path.join(out, "installed-dashboard.webm"));
    await video.delete();
    assert.deepEqual(errors, []);
    console.log(
      "PASS packaged watcher and CLI agree at " +
        bytes +
        ", live timeline, interrupted refresh and recovery; loopback only.",
    );
  } finally {
    await browser.close();
  }
}
main().catch((e) => {
  console.error(e.message.replace(/#key=[0-9a-f]+/gi, "#key=REDACTED"));
  process.exitCode = 1;
});
