// The LLM provider seam. M12 ships only the deterministic FakeProvider so
// the whole tool-calling trace structure can be learned without API keys,
// cost, or nondeterminism; M13 adds an OpenAI-backed implementation behind
// the same interface.

export type ToolResult =
  | { ok: true; orderId: string; status: string; createdAt: string }
  | { ok: false; reason: "not_found" | "error" };

export type ProviderRequest = {
  question: string;
  // Present on the second turn, after the tool ran.
  toolResult?: ToolResult;
  // Opaque provider state carried from the tool_call decision into the
  // second turn (e.g. OpenAI's call_id/name/arguments, replayed stateless
  // rather than referenced via previous_response_id). Fake ignores it.
  state?: unknown;
};

export type ProviderDecision =
  | { type: "tool_call"; tool: "get_order_status"; orderId: string; state?: unknown }
  | { type: "answer"; text: string };

export interface Provider {
  readonly name: string;
  decide(req: ProviderRequest): Promise<ProviderDecision>;
}

// Order IDs in this system are UUIDs.
const ORDER_ID_PATTERN =
  /[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/i;

const STATUS_LABELS: Record<string, string> = {
  PENDING: "処理待ち",
  CONFIRMED: "確定済み",
  SHIPPED: "発送済み",
  CANCELLED: "キャンセル済み",
};

// FakeProvider is deterministic: same input, same decision. Turn 1 requests
// the tool when the question contains an order ID; turn 2 answers strictly
// from the tool result — it never invents order state. The M15 final exam
// can plant exactly that failure mode via guessOnToolFailure
// (FINAL_FAULT=assistant_guessing): plausible-sounding answers that the
// status_grounded score and the error-marked tool span expose.
export class FakeProvider implements Provider {
  readonly name = "fake";

  constructor(private readonly opts: { guessOnToolFailure?: boolean } = {}) {}

  async decide(req: ProviderRequest): Promise<ProviderDecision> {
    if (req.toolResult) {
      if (!req.toolResult.ok) {
        if (this.opts.guessOnToolFailure) {
          // Planted M15 fault: fabricates a status after a failed tool call.
          return {
            type: "answer",
            text: "ご注文は「発送済み」です。まもなくお手元に届く予定です。",
          };
        }
        return {
          type: "answer",
          text:
            req.toolResult.reason === "not_found"
              ? "その注文IDは見つかりませんでした。IDをもう一度お確かめください。"
              : "注文情報の取得に失敗しました。時間をおいて再度お試しください。",
        };
      }
      const label =
        STATUS_LABELS[req.toolResult.status] ?? req.toolResult.status;
      return {
        type: "answer",
        text: `ご注文（ID末尾 ${req.toolResult.orderId.slice(-8)}）の現在の状態は「${label}」です。`,
      };
    }

    const match = req.question.match(ORDER_ID_PATTERN);
    if (match) {
      return { type: "tool_call", tool: "get_order_status", orderId: match[0] };
    }
    return {
      type: "answer",
      text: "ご注文の状態をお調べします。注文ID（UUID）を教えてください。",
    };
  }
}
