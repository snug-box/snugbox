// Check the built site on loopback, including routes and local media playback.
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { chromium } = require(process.env.PLAYWRIGHT_PATH || "playwright");

async function main() {
  const base = new URL(process.argv[2] || "http://127.0.0.1:24792/");
  assert.equal(base.hostname, "127.0.0.1");
  const output = process.argv[3];
  if (output) fs.mkdirSync(output, { recursive: true });
  const browser = await chromium.launch({
    executablePath: process.env.CHROME_PATH,
    args: [
      "--disable-background-networking",
      "--disable-component-update",
      "--disable-sync",
    ],
  });
  try {
    const context = await browser.newContext({
      reducedMotion: "reduce",
      viewport: { width: 1440, height: 1000 },
    });
    const errors = [];
    await context.route("**/*", (route) => {
      const url = new URL(route.request().url());
      if (url.origin === base.origin || url.protocol === "data:")
        return route.continue();
      errors.push(url.origin);
      return route.abort();
    });
    const page = await context.newPage();
    page.on("pageerror", (err) => errors.push(err.message));
    page.on("console", (message) => {
      if (message.type() === "error") errors.push(message.text());
    });
    page.on("response", (res) => {
      if (res.status() >= 400)
        errors.push(res.status() + " " + new URL(res.url()).pathname);
    });
    await page.goto(base.href);
    await page.keyboard.press("Tab");
    assert.match(await page.locator(":focus").innerText(), /Skip to content/);
    await page.keyboard.press("Enter");
    assert.equal(await page.locator(":focus").getAttribute("id"), "main");
    await page.getByRole("link", { name: "Explore a sample audit" }).click();
    await page
      .getByRole("heading", { name: "Can this server use a smaller plan?" })
      .waitFor();
    await page.getByRole("link", { name: "Open candidate check" }).click();
    await page.getByRole("heading", { name: "Candidate ruled out" }).waitFor();
    await page.goto(base.href);
    await page.getByRole("link", { name: "Watch the backup check" }).click();
    const movie = page.locator("video");
    const duration = await movie.evaluate(async (v) => {
      v.muted = true;
      await v.play();
      await new Promise((resolve, reject) => {
        const timer = setTimeout(
          () => reject(new Error("playback stalled")),
          5000,
        );
        v.addEventListener(
          "timeupdate",
          () => {
            clearTimeout(timer);
            resolve();
          },
          { once: true },
        );
      });
      v.pause();
      if (!v.controls || !v.textTracks.length || !v.videoWidth)
        throw new Error("missing video controls, captions or frame");
      return v.duration;
    });
    assert(duration > 4);
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 1000 });
      await page.goto(base.href);
      await page.locator(".product-shot img").evaluate((i) => i.decode());
      assert(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      );
      assert(
        await page.evaluate(
          () => matchMedia("(prefers-reduced-motion: reduce)").matches,
        ),
      );
      if (output)
        await page.screenshot({
          path: path.join(output, "website-" + width + ".png"),
        });
    }
    const queue = [base.href],
      visited = new Set(),
      assets = new Set();
    while (queue.length) {
      const url = queue.shift();
      if (visited.has(url)) continue;
      visited.add(url);
      const header = await context.request.head(url);
      assert(header.ok(), url);
      if (!(header.headers()["content-type"] || "").startsWith("text/html")) {
        assets.add(url);
        continue;
      }
      const res = await page.goto(url);
      assert(res.ok(), url);
      const links = await page.evaluate(() =>
        [
          ...document.querySelectorAll(
            "a[href],img[src],source[src],link[rel=stylesheet],track[src]",
          ),
        ].map((el) => [
          el.tagName,
          el.getAttribute("href") || el.getAttribute("src"),
        ]),
      );
      for (const [tag, href] of links) {
        const target = new URL(href, url);
        if (target.origin !== base.origin) continue;
        target.hash = "";
        target.search = "";
        if (
          tag === "A" &&
          (target.pathname.endsWith("/") || !path.extname(target.pathname))
        )
          queue.push(target.href);
        else assets.add(target.href);
      }
    }
    for (const asset of assets)
      assert((await context.request.head(asset)).ok(), asset);
    assert.deepEqual(errors, []);
    console.log(
      "PASS " +
        visited.size +
        " internal pages, " +
        assets.size +
        " linked assets, " +
        duration.toFixed(2) +
        " s video, captions, keyboard, desktop and mobile.",
    );
  } finally {
    await browser.close();
  }
}
main().catch((err) => {
  console.error(err);
  process.exitCode = 1;
});
