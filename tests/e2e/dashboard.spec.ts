import { expect, test, type Page } from "@playwright/test";

// Loads the dashboard for Alice in the given mode and returns the API
// requests the browser actually made for it.
async function loadDashboard(page: Page, mode: "rest" | "graphql") {
  await page.goto("/");

  const userSelect = page.getByTestId("user-select");
  await expect(userSelect).not.toBeEmpty();
  await userSelect.selectOption({ label: "Alice" });
  await page.getByTestId(`mode-${mode}`).check();

  const apiRequests: string[] = [];
  page.on("request", (req) => {
    const url = req.url();
    if (url.includes("/rest/") || url.includes("/graphql")) {
      apiRequests.push(url);
    }
  });

  await page.getByTestId("load-dashboard").click();
  await expect(page.getByTestId("user-name")).toHaveText("Alice");
  return apiRequests;
}

type DashboardSnapshot = {
  points: string;
  orderCount: number;
  itemCount: number;
};

async function snapshot(page: Page): Promise<DashboardSnapshot> {
  return {
    points: (await page.getByTestId("user-points").textContent()) ?? "",
    orderCount: await page.getByTestId("order").count(),
    itemCount: await page.getByTestId("order-item").count(),
  };
}

// M2 acceptance criteria: the REST dashboard needs multiple HTTP requests,
// and the page displays both the dashboard content and the request count.
test("REST mode renders the dashboard with three API requests", async ({
  page,
}) => {
  const apiRequests = await loadDashboard(page, "rest");

  await expect(page.getByTestId("user-points")).toHaveText(/^\d+$/);

  // The seeded Alice always has orders; at most 3 are shown.
  const orders = page.getByTestId("order");
  await expect(orders.first()).toBeVisible();
  expect(await orders.count()).toBeLessThanOrEqual(3);

  // Every rendered item shows a product name and its stock.
  await expect(page.getByTestId("order-item").first()).toContainText("Product");
  await expect(page.getByTestId("item-stock").first()).toContainText("残り");

  // The UI reports what the browser actually did: 3 REST requests.
  await expect(page.getByTestId("metric-requests")).toHaveText("3");
  expect(apiRequests).toHaveLength(3);

  // Metrics panel shows bytes, duration, DB query count, and the trace ID.
  await expect(page.getByTestId("metric-bytes")).toHaveText(/^\d+$/);
  await expect(page.getByTestId("metric-db-queries")).toHaveText(/^\d+$/);
  await expect(page.getByTestId("metric-trace-id")).toHaveText(/^[0-9a-f]{32}$/);
});

// M3 acceptance criteria: one named GraphQL operation fetches the same
// dashboard in a single request.
test("GraphQL mode shows the same dashboard with one request", async ({
  page,
}) => {
  const restRequests = await loadDashboard(page, "rest");
  const restView = await snapshot(page);
  expect(restRequests).toHaveLength(3);

  const graphqlRequests: string[] = [];
  page.on("request", (req) => {
    if (req.url().includes("/graphql")) {
      graphqlRequests.push(req.url());
    }
  });
  await page.getByTestId("mode-graphql").check();
  await page.getByTestId("load-dashboard").click();
  await expect(page.getByTestId("metric-mode")).toHaveText("GraphQL");

  // Same screen content in both modes...
  const graphqlView = await snapshot(page);
  expect(graphqlView).toEqual(restView);
  await expect(page.getByTestId("item-stock").first()).toContainText("残り");

  // ...but a single named operation instead of three REST calls.
  await expect(page.getByTestId("metric-requests")).toHaveText("1");
  expect(graphqlRequests).toHaveLength(1);
  await expect(page.getByTestId("metric-db-queries")).toHaveText(/^\d+$/);
  await expect(page.getByTestId("metric-trace-id")).toHaveText(/^[0-9a-f]{32}$/);
});
