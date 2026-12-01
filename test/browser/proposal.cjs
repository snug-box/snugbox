// Compare the installed dashboard with both reports from the release CLI.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { chromium } = require(process.env.PLAYWRIGHT_PATH || "playwright");

async function main() {
  const [dir, output] = process.argv.slice(2);
  const local = (file) => fs.readFileSync(path.join(dir, file), "utf8");
  const address = new URL(local("address").trim());
  assert.equal(address.hostname, "127.0.0.1");
  address.search = "?view=candidate";
  const cli = JSON.parse(local("candidate.json"));
  const browser = await chromium.launch({
    executablePath: process.env.CHROME_PATH,
    args: [
      "--disable-background-networking",
      "--disable-component-update",
      "--disable-sync",
    ],
  });
  try {
    const page = await browser.newPage({
      viewport: { width: 1440, height: 1000 },
      reducedMotion: "reduce",
      acceptDownloads: true,
    });
    const errors = [];
    await page.route("**/*", (r) => {
      const u = new URL(r.request().url());
      if (u.origin === address.origin || u.protocol === "blob:")
        return r.continue();
      errors.push("external request");
      return r.abort();
    });
    page.on("pageerror", (e) => errors.push(e.message));
    const start = performance.now();
    await page.goto(address.href);
    await page.getByRole("heading", { name: "Candidate ruled out" }).waitFor();
    const elapsed = performance.now() - start;
    assert.equal(cli.worst_margin_bytes, -256 * 2 ** 20);
    assert.equal(cli.baseline_required_bytes, 3072 * 2 ** 20);
    const display = await page.locator("#view").innerText();
    for (const value of ["3,072 MiB", "3,584 MiB", "3,840 MiB", "-256 MiB"])
      assert(display.includes(value));
    for (const kind of ["Markdown", "JSON"]) {
      const [download] = await Promise.all([
        page.waitForEvent("download"),
        page.getByRole("button", { name: "Download " + kind }).click(),
      ]);
      const body = fs.readFileSync(await download.path(), "utf8");
      if (kind === "JSON") assert.deepEqual(JSON.parse(body), cli);
      else assert.equal(body, local("candidate.md"));
      assert(!body.includes("private-backup"));
    }
    await page.screenshot({
      path: path.join(output, "installed-proposal.png"),
    });
    await page.getByRole("link", { name: "Inspect deciding interval" }).click();
    await page
      .getByRole("heading", { name: "Workloads at the selection" })
      .waitFor();
    assert.equal(
      new URL(page.url()).searchParams.get("from"),
      cli.decision_window.from,
    );
    assert.equal(
      new URL(page.url()).searchParams.get("to"),
      cli.decision_window.to,
    );
    assert.equal(
      new URL(page.url()).searchParams.get("at"),
      cli.contributor_time,
    );
    assert.deepEqual(errors, []);
    console.log(
      "PASS CLI JSON and Markdown match both browser downloads, decisive UTC selection and redaction. Candidate view rendered in " +
        elapsed.toFixed(0) +
        " ms.",
    );
  } finally {
    await browser.close();
  }
}
main().catch((e) => {
  console.error(e.message.replace(/#key=[0-9a-f]+/gi, "#key=REDACTED"));
  process.exitCode = 1;
});
