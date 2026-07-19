import { expect, test, type Page } from "@playwright/test";

// Selects Alice and the first product, then sets the quantity. Returns once
// the selects have settled so the caller can submit.
async function fillOrderForm(page: Page, quantity: number) {
  await page.goto("/order");

  const userSelect = page.getByTestId("order-user-select");
  await expect(userSelect).not.toBeEmpty();
  await userSelect.selectOption({ label: "Alice" });

  const productSelect = page.getByTestId("order-product-select");
  await expect(productSelect).not.toBeEmpty();

  const qtyInput = page.getByTestId("order-qty");
  await qtyInput.fill(String(quantity));
}

// M2-screen acceptance criteria (handson-plan §13, screen 2): the Create
// Order form renders and shows which inventory backend serves the request.
test("form renders with the inventory mode chip", async ({ page }) => {
  await page.goto("/order");

  await expect(page.getByTestId("order-user-select")).not.toBeEmpty();
  await expect(page.getByTestId("order-product-select")).not.toBeEmpty();
  await expect(page.getByTestId("inventory-mode")).toHaveText(/^(local|grpc)$/);
});

// A quantity far above any seeded stock (services/api/cmd/seed/main.go seeds
// every product with Stock: 50) deterministically triggers the GraphQL
// resolver's INSUFFICIENT_STOCK path (see services/api/graph/schema.resolvers.go)
// without depending on which product happens to be selected.
test("an excessive quantity fails with INSUFFICIENT_STOCK", async ({ page }) => {
  await fillOrderForm(page, 999999);
  await page.getByTestId("order-submit").click();

  await expect(page.getByTestId("order-error")).toContainText("INSUFFICIENT_STOCK");
  await expect(page.getByTestId("order-result")).toHaveCount(0);
});

// M3 acceptance criteria: creating an order with qty=1 succeeds and surfaces
// the order status and a real Trace ID (32 hex chars, same contract as the
// dashboard's metric-trace-id).
// Note: each run consumes 1 unit of the first product's seeded stock (50).
// If this test starts failing with INSUFFICIENT_STOCK after many runs
// against the same database, run `make seed` to reset the stock.
test("creating an order with qty=1 succeeds", async ({ page }) => {
  await fillOrderForm(page, 1);
  await page.getByTestId("order-submit").click();

  await expect(page.getByTestId("order-status")).not.toBeEmpty();
  await expect(page.getByTestId("order-trace-id")).toHaveText(/^[0-9a-f]{32}$/);
});
