import { expect, test } from "@playwright/test";

// M2 acceptance criteria: the REST dashboard needs multiple HTTP requests,
// and the page displays both the dashboard content and the request count.
test("REST mode renders the dashboard with three API requests", async ({
  page,
}) => {
  await page.goto("/");

  const userSelect = page.getByTestId("user-select");
  await expect(userSelect).not.toBeEmpty();
  await userSelect.selectOption({ label: "Alice" });

  const apiRequests: string[] = [];
  page.on("request", (req) => {
    if (req.url().includes("/rest/")) {
      apiRequests.push(req.url());
    }
  });

  await page.getByTestId("load-dashboard").click();

  await expect(page.getByTestId("user-name")).toHaveText("Alice");
  await expect(page.getByTestId("user-points")).toHaveText(/^\d+$/);

  // The seeded Alice always has orders; at most 3 are shown.
  const orders = page.getByTestId("order");
  await expect(orders.first()).toBeVisible();
  expect(await orders.count()).toBeLessThanOrEqual(3);

  // Every rendered item shows a product name and its stock.
  const firstItem = page.getByTestId("order-item").first();
  await expect(firstItem).toContainText("Product");
  await expect(page.getByTestId("item-stock").first()).toContainText("残り");

  // The UI reports what the browser actually did: 3 REST requests.
  await expect(page.getByTestId("metric-requests")).toHaveText("3");
  expect(apiRequests).toHaveLength(3);

  // Metrics panel shows bytes, duration, and the debug trace ID.
  await expect(page.getByTestId("metric-bytes")).toHaveText(/^\d+$/);
  await expect(page.getByTestId("metric-trace-id")).toHaveText(/^[0-9a-f]{32}$/);
});
