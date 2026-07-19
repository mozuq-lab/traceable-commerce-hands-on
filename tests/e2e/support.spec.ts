import { expect, test } from "@playwright/test";

// AI Support screen (handson-plan §13, screen 3): a question to the
// assistant service surfaces the answer, tool-call count, provider chip,
// and Trace ID. Precondition: assistant runs with LLM_PROVIDER=fake
// (.env.example's default — no API key needed) so responses are
// deterministic (services/assistant/src/provider.ts's FakeProvider).

// B4's ask response types trace_id as string|null (services/assistant/src/
// server.ts); the Support screen shows this exact text when it is null
// (apps/web/app/support/page.tsx's NO_TRACE_TEXT). Assert either shape
// instead of assuming tracing is always wired up.
const NULL_TRACE_TEXT =
  "トレースIDなし（トレーシングが有効になっていない可能性があります）";

test("a plain question returns an answer with provider and trace metadata", async ({
  page,
}) => {
  await page.goto("/support");

  await page.getByTestId("support-question").fill("こんにちは");
  await page.getByTestId("support-submit").click();

  await expect(page.getByTestId("support-answer")).not.toBeEmpty();
  await expect(page.getByTestId("support-provider")).toHaveText("fake");
  await expect(page.getByTestId("support-tool-calls")).toHaveText(/^\d+$/);

  const traceIdText =
    (await page.getByTestId("support-trace-id").textContent()) ?? "";
  expect(
    traceIdText === NULL_TRACE_TEXT || /^[0-9a-f]{32}$/.test(traceIdText),
  ).toBe(true);
});

// A question containing an order-shaped ID makes the FakeProvider request
// the get_order_status tool exactly once (services/assistant/src/
// provider.ts), regardless of whether the order actually exists — the tool
// call happens before the lookup result is known.
test("a question containing an order ID triggers exactly one tool call", async ({
  page,
}) => {
  await page.goto("/support");

  await page
    .getByTestId("support-question")
    .fill("注文 0d9f7a70-1111-2222-3333-444455556666 の状態は？");
  await page.getByTestId("support-submit").click();

  await expect(page.getByTestId("support-tool-calls")).toHaveText("1");
  await expect(page.getByTestId("support-answer")).not.toBeEmpty();
});
