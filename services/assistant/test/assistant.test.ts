// All tests run without API keys or a network — that is M12's acceptance
// criteria for the fake-provider milestone.
import { describe, expect, it } from "vitest";

import { answerQuestion, ValidationError } from "../src/assistant.js";
import { FakeProvider, type ToolResult } from "../src/provider.js";
import { evaluateAnswer } from "../src/scores.js";

const ORDER_ID = "0d9f7a70-1111-2222-3333-444455556666";

function deps(toolResult: ToolResult) {
  const calls: string[] = [];
  return {
    calls,
    provider: new FakeProvider(),
    getOrderStatus: async (orderId: string) => {
      calls.push(orderId);
      return toolResult;
    },
  };
}

describe("FakeProvider", () => {
  it("requests the tool when the question contains an order ID", async () => {
    const decision = await new FakeProvider().decide({
      question: `注文 ${ORDER_ID} はいつ届きますか？`,
    });
    expect(decision).toEqual({
      type: "tool_call",
      tool: "get_order_status",
      orderId: ORDER_ID,
    });
  });

  it("asks for an order ID when none is present", async () => {
    const decision = await new FakeProvider().decide({
      question: "注文の状態を教えて",
    });
    expect(decision.type).toBe("answer");
  });

  it("is deterministic", async () => {
    const provider = new FakeProvider();
    const q = { question: `order ${ORDER_ID}` };
    expect(await provider.decide(q)).toEqual(await provider.decide(q));
  });
});

describe("answerQuestion", () => {
  it("runs the tool flow and answers from the tool result", async () => {
    const d = deps({
      ok: true,
      orderId: ORDER_ID,
      status: "SHIPPED",
      createdAt: "2026-07-12T09:00:00Z",
    });

    const result = await answerQuestion(d, `注文 ${ORDER_ID} の状態は？`);

    expect(d.calls).toEqual([ORDER_ID]);
    expect(result.toolCalls).toBe(1);
    expect(result.answer).toContain("発送済み");
    // Grounded strictly in the tool result — no fabricated dates.
    expect(result.answer).not.toMatch(/\d{1,2}月\d{1,2}日/);
  });

  it("does not fabricate a status when the order is missing", async () => {
    const d = deps({ ok: false, reason: "not_found" });

    const result = await answerQuestion(d, `注文 ${ORDER_ID} の状態は？`);

    expect(result.toolCalls).toBe(1);
    expect(result.answer).toContain("見つかりませんでした");
  });

  it("answers without a tool call when no order ID is given", async () => {
    const d = deps({ ok: false, reason: "error" });

    const result = await answerQuestion(d, "こんにちは");

    expect(d.calls).toEqual([]);
    expect(result.toolCalls).toBe(0);
    expect(result.answer).toContain("注文ID");
  });

  it("rejects invalid input", async () => {
    const d = deps({ ok: false, reason: "error" });

    await expect(answerQuestion(d, 42)).rejects.toBeInstanceOf(ValidationError);
    await expect(answerQuestion(d, "")).rejects.toBeInstanceOf(ValidationError);
  });
});

describe("answerQuestion provider metadata", () => {
  it("reports the fake provider's name with no model or usage (B4 contract)", async () => {
    const d = deps({ ok: false, reason: "error" });

    const result = await answerQuestion(d, "こんにちは");

    expect(result.provider).toBe("fake");
    expect(result.model).toBeNull();
    expect(result.usage).toBeNull();
  });

  it("still reports the fake provider after a tool call", async () => {
    const d = deps({
      ok: true,
      orderId: ORDER_ID,
      status: "SHIPPED",
      createdAt: "2026-07-12T09:00:00Z",
    });

    const result = await answerQuestion(d, `注文 ${ORDER_ID} の状態は？`);

    expect(result.provider).toBe("fake");
    expect(result.model).toBeNull();
    expect(result.usage).toBeNull();
  });
});

describe("M15 final-exam fault: assistant_guessing", () => {
  it("fabricates a status after tool failure — and the grounding score catches it", async () => {
    const guessing = {
      provider: new FakeProvider({ guessOnToolFailure: true }),
      getOrderStatus: async () => ({ ok: false, reason: "error" }) as const,
    };

    const result = await answerQuestion(guessing, `注文 ${ORDER_ID} の状態は？`);

    // The fault produces a plausible but ungrounded answer...
    expect(result.answer).toContain("発送済み");

    // ...which the deterministic evals flag: this is how the learner can
    // detect the fabrication without reading the code.
    const scores = evaluateAnswer({
      answer: result.answer,
      toolCalls: result.toolCalls,
      toolResult: { ok: false, reason: "error" },
      decision: { type: "answer", text: result.answer },
    });
    expect(scores.tool_success).toBe(0);
    expect(scores.status_grounded).toBe(0);
  });
});
