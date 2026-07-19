import { expect, test } from "@playwright/test";

// Lab Guide screen (handson-plan §13, screen 4). Unlike the other three
// screens, this one talks to no backend service at all — it is a static
// summary of docs/labs/*.md (apps/web/lib/labs-data.ts) plus learner input
// persisted to localStorage (key `lab-guide:v1:<id>`). These specs only
// need the web dev server, not the full stack.

// M2's card has exactly one prediction (apps/web/lib/labs-data.ts), so its
// input carries testid "lab-pred-m2-1" (contract: lab-pred-<id>-<n>).
test("a prediction input persists across reload", async ({ page }) => {
  await page.goto("/labs");

  const predInput = page.getByTestId("lab-pred-m2-1");
  await predInput.fill("3回だと思う");
  await expect(predInput).toHaveValue("3回だと思う");

  await page.reload();

  await expect(page.getByTestId("lab-pred-m2-1")).toHaveValue("3回だと思う");
});

test("the done checkbox persists across reload", async ({ page }) => {
  await page.goto("/labs");

  const doneCheckbox = page.getByTestId("lab-done-m2");
  await expect(doneCheckbox).not.toBeChecked();
  await doneCheckbox.check();
  await expect(doneCheckbox).toBeChecked();

  await page.reload();

  await expect(page.getByTestId("lab-done-m2")).toBeChecked();
});

// Predict-first learning loop (Task B7): 期待される観測結果 must start
// collapsed so a learner writes their prediction/observation before peeking
// at the answer.
test("expected observations stay collapsed until opened", async ({ page }) => {
  await page.goto("/labs");

  const details = page.getByTestId("lab-expected-toggle-m2");
  const isOpenInitially = await details.evaluate(
    (el) => (el as HTMLDetailsElement).open,
  );
  expect(isOpenInitially).toBe(false);

  await page.getByText("期待される観測結果（実行後に開く）").first().click();

  const isOpenAfterClick = await details.evaluate(
    (el) => (el as HTMLDetailsElement).open,
  );
  expect(isOpenAfterClick).toBe(true);
});
