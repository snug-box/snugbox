// Use the local axe-core file in AXE_PATH against a built site on loopback.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const { chromium } = require(process.env.PLAYWRIGHT_PATH || "playwright");

async function main() {
  const base = new URL(process.argv[2]);
  assert.equal(base.hostname, "127.0.0.1");
  const source = fs.readFileSync(process.env.AXE_PATH, "utf8");
  const browser = await chromium.launch({
    executablePath: process.env.CHROME_PATH,
    args: ["--disable-background-networking", "--disable-component-update"],
  });
  let failures = 0;
  try {
    for (const width of [1440, 390]) {
      const page = await browser.newPage({
        viewport: { width, height: 900 },
        reducedMotion: "reduce",
      });
      await page.route("**/*", (r) =>
        new URL(r.request().url()).origin === base.origin
          ? r.continue()
          : r.abort(),
      );
      for (const route of [
        "",
        "docs/install/",
        "sample/?view=overview",
        "sample/?view=sizing",
        "sample/?view=timeline&period=peak",
        "sample/?view=flow&audit=blocked",
        "sample/?view=candidate",
        "sample/?view=plans",
        "sample/?view=fixes",
      ]) {
        await page.goto(new URL(route, base).href);
        if (route.startsWith("sample"))
          await page.locator("#view[aria-busy=false]").waitFor();
        await page.evaluate(source);
        const issues = await page.evaluate(async () => {
          const results = await axe.run(document, {
            runOnly: {
              type: "tag",
              values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"],
            },
          });
          return results.violations.map((v) => ({
            rule: v.id,
            nodes: v.nodes
              .map((n) => ({ element: n.target, detail: n.failureSummary }))
              .slice(0, 3),
          }));
        });
        failures += issues.length;
        console.log(
          width,
          route || "/",
          issues.length ? JSON.stringify(issues) : "PASS",
        );
      }
      await page.close();
    }
    assert.equal(failures, 0);
  } finally {
    await browser.close();
  }
}
main().catch((e) => {
  console.error(e.message);
  process.exitCode = 1;
});
