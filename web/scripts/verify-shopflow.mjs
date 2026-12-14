// Independent browser verification of an already prepared ShopFlow preview.
// Never place an order, request a reset, load a saved session or print rows.
import { chromium } from "@playwright/test";
import { isDeepStrictEqual } from "node:util";

const args = process.argv.slice(2);
const [web, api, pr, commit, scenario] = args;
const recipes = ["catalog-cache", "order-validation", "order-notification"];
function isOrigin(value) {
  try {
    const url = new URL(value);
    return (
      ["http:", "https:"].includes(url.protocol) &&
      (value === url.origin || value === url.origin + "/")
    );
  } catch {
    return false;
  }
}
if (
  args.length !== 5 ||
  !isOrigin(web) ||
  !isOrigin(api) ||
  !/^[1-9][0-9]*$/.test(pr) ||
  !/^(?:[a-f0-9]{40}|[a-f0-9]{64})$/.test(commit) ||
  !recipes.includes(scenario)
) {
  console.error(
    "Usage: npm run qa:shopflow -- WEB_ORIGIN API_ORIGIN PR_NUMBER FULL_COMMIT SCENARIO",
  );
  process.exit(2);
}
const storefront = new URL(web).origin;
const service = new URL(api).origin;
let stage = "launch-chromium";
let browser;
function check(passed) {
  if (!passed) throw new Error("Browser check failed");
}

try {
  browser = await chromium.launch({ headless: true });
  const context = await browser.newContext({ serviceWorkers: "block" });
  // Only the two expected origins and read operations are part of this check.
  await context.route("**/*", (route) => {
    const req = route.request();
    const url = new URL(req.url());
    const allowed =
      (url.origin === storefront &&
        ["/", "/config.js", "/app.js"].includes(url.pathname)) ||
      (url.origin === service &&
        ["/health", "/api/products", "/api/orders"].includes(url.pathname));
    return req.method() === "GET" && allowed && !url.search
      ? route.continue()
      : route.abort();
  });
  const page = await context.newPage();
  page.setDefaultTimeout(10000);
  const read = (path) =>
    page.evaluate(async (url) => {
      const res = await fetch(url, {
        cache: "no-store",
        signal: AbortSignal.timeout(8000),
      });
      if (res.status !== 200) throw new Error("Unexpected API status");
      return res.json();
    }, service + path);

  let firstCatalog;
  for (const load of ["open", "reload"]) {
    stage = load + "-storefront";
    const [response, products] = await Promise.all([
      load === "open" ? page.goto(storefront) : page.reload(),
      page.waitForResponse(service + "/api/products"),
    ]);
    check(response?.ok() && products.status() === 200);
    stage = "revision";
    const config = await page.evaluate(() => window.SHOPFLOW);
    const health = await read("/health");
    check(
      new URL(config.apiUrl).origin === service &&
        config.pr === pr &&
        config.sha === commit.slice(0, 7) &&
        health.status === "ok" &&
        health.pr === pr &&
        health.sha === commit,
    );
    stage = "catalog";
    const catalog = await products.json();
    check(Array.isArray(catalog));
    if (firstCatalog) check(isDeepStrictEqual(catalog, firstCatalog));
    firstCatalog = catalog;
    await page.waitForFunction((items) => {
      const list = document.querySelector("#products");
      return (
        list?.children.length === items.length &&
        items.every((item, i) => {
          const row = list.children[i];
          return (
            row.firstChild?.textContent === item.name &&
            row.querySelector("button")?.textContent ===
              "Buy $" + (item.price_cents / 100).toFixed(2)
          );
        })
      );
    }, catalog);
  }
  stage = "orders";
  const orders = await read("/api/orders");
  check(Array.isArray(orders));
  if (scenario === "order-notification") {
    check(
      firstCatalog.length > 0 &&
        orders.length === 1 &&
        orders[0].product_id === firstCatalog[0].id &&
        orders[0].quantity === 1 &&
        typeof orders[0].notified_at === "string" &&
        Number.isFinite(Date.parse(orders[0].notified_at)),
    );
  } else {
    check(orders.length === 0);
  }
  console.log(
    JSON.stringify({
      scenario,
      pr,
      commit,
      browser: browser.version(),
      result: "passed",
      checkedAt: new Date().toISOString(),
    }),
  );
} catch {
  // Playwright errors can include private origins and response content.
  console.error(
    JSON.stringify({ scenario, pr, commit, result: "failed", stage }),
  );
  process.exitCode = 1;
} finally {
  await browser?.close();
}
