// Deterministic answer-quality evals (plan M13). These are the cheap,
// always-on scores; human feedback arrives separately via
// POST /assistant/feedback.
import type { ProviderDecision, ToolResult } from "./provider.js";

export type Scores = {
  tool_success: number;
  status_grounded: number;
  no_fabricated_delivery_date: number;
};

const STATUS_WORDS = ["処理待ち", "確定済み", "発送済み", "キャンセル済み"];
// Absolute dates like 7月15日 / 2026-07-15 — the fake tool never returns a
// delivery date, so any date in an answer is fabricated.
const DATE_PATTERN = /\d{1,2}月\d{1,2}日|\d{4}-\d{2}-\d{2}/;

export function evaluateAnswer(input: {
  answer: string;
  toolCalls: number;
  toolResult?: ToolResult;
  decision: ProviderDecision;
}): Scores {
  const toolSuccess =
    input.toolCalls === 0 ? 1 : input.toolResult?.ok === true ? 1 : 0;

  // Grounded = any status word in the answer matches what the tool actually
  // returned; answers that name no status are grounded by definition.
  let grounded = 1;
  const claimed = STATUS_WORDS.filter((w) => input.answer.includes(w));
  if (claimed.length > 0) {
    if (input.toolResult?.ok === true) {
      const actual = statusLabel(input.toolResult.status);
      grounded = claimed.every((w) => w === actual) ? 1 : 0;
    } else {
      grounded = 0; // named a status without a successful tool result
    }
  }

  return {
    tool_success: toolSuccess,
    status_grounded: grounded,
    no_fabricated_delivery_date: DATE_PATTERN.test(input.answer) ? 0 : 1,
  };
}

function statusLabel(status: string): string {
  switch (status) {
    case "PENDING":
      return "処理待ち";
    case "CONFIRMED":
      return "確定済み";
    case "SHIPPED":
      return "発送済み";
    case "CANCELLED":
      return "キャンセル済み";
    default:
      return status;
  }
}
