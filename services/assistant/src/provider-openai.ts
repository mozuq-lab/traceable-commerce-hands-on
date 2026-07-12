// OpenAI-backed Provider using the Responses API with function calling.
// Implemented over fetch (no SDK): the lab wants the wire shape visible, and
// tests can point OPENAI_BASE_URL at a stub server — no key, no cost.
import type {
  Provider,
  ProviderDecision,
  ProviderRequest,
} from "./provider.js";

const TOOL_DEFINITION = {
  type: "function",
  name: "get_order_status",
  description: "注文IDから現在の注文状態を取得する",
  parameters: {
    type: "object",
    properties: {
      order_id: { type: "string", description: "注文ID（UUID）" },
    },
    required: ["order_id"],
    additionalProperties: false,
  },
} as const;

// promptVersion is recorded with every generation in Langfuse; bump it when
// SYSTEM_PROMPT changes so quality regressions can be tied to prompt edits.
export const PROMPT_VERSION = "support-answer-v1";

const SYSTEM_PROMPT = [
  "あなたはECサイトのサポート担当です。",
  "注文の状態はget_order_statusツールの結果だけを根拠に答え、",
  "ツールが失敗したときは推測せずその旨を伝えてください。",
  "配達予定日など、ツール結果にない情報を作り出してはいけません。",
].join("");

type OpenAIConfig = {
  apiKey: string;
  model: string;
  baseUrl: string;
};

type ResponsesOutput = {
  id: string;
  output?: Array<
    | { type: "function_call"; call_id: string; name: string; arguments: string }
    | { type: "message"; content?: Array<{ type: string; text?: string }> }
  >;
  usage?: { input_tokens?: number; output_tokens?: number };
};

export type OpenAITurnInfo = {
  model: string;
  usage?: { inputTokens?: number; outputTokens?: number };
};

export class OpenAIProvider implements Provider {
  readonly name = "openai";
  // Filled after each turn so the caller can record usage in Langfuse.
  lastTurn: OpenAITurnInfo | null = null;

  constructor(private readonly cfg: OpenAIConfig) {}

  async decide(req: ProviderRequest): Promise<ProviderDecision> {
    const body = req.toolResult
      ? {
          model: this.cfg.model,
          previous_response_id: (req.state as { responseId: string; callId: string }).responseId,
          input: [
            {
              type: "function_call_output",
              call_id: (req.state as { responseId: string; callId: string }).callId,
              output: JSON.stringify(req.toolResult),
            },
          ],
          tools: [TOOL_DEFINITION],
        }
      : {
          model: this.cfg.model,
          instructions: SYSTEM_PROMPT,
          input: req.question,
          tools: [TOOL_DEFINITION],
        };

    const res = await fetch(`${this.cfg.baseUrl}/v1/responses`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Authorization: `Bearer ${this.cfg.apiKey}`,
      },
      body: JSON.stringify(body),
      signal: AbortSignal.timeout(30_000),
    });
    if (!res.ok) {
      throw new Error(`openai responses api returned ${res.status}`);
    }
    const parsed = (await res.json()) as ResponsesOutput;
    this.lastTurn = {
      model: this.cfg.model,
      usage: parsed.usage && {
        inputTokens: parsed.usage.input_tokens,
        outputTokens: parsed.usage.output_tokens,
      },
    };

    for (const item of parsed.output ?? []) {
      if (item.type === "function_call" && item.name === "get_order_status") {
        const args = JSON.parse(item.arguments) as { order_id?: string };
        if (!args.order_id) {
          throw new Error("openai requested get_order_status without order_id");
        }
        return {
          type: "tool_call",
          tool: "get_order_status",
          orderId: args.order_id,
          state: { responseId: parsed.id, callId: item.call_id },
        };
      }
    }
    const text = (parsed.output ?? [])
      .flatMap((item) => (item.type === "message" ? (item.content ?? []) : []))
      .filter((c) => c.type === "output_text")
      .map((c) => c.text ?? "")
      .join("");
    if (!text) {
      throw new Error("openai returned neither a tool call nor text");
    }
    return { type: "answer", text };
  }
}

export function openAIProviderFromEnv(env: NodeJS.ProcessEnv): OpenAIProvider {
  const apiKey = env.OPENAI_API_KEY;
  if (!apiKey) {
    throw new Error("LLM_PROVIDER=openai requires OPENAI_API_KEY");
  }
  return new OpenAIProvider({
    apiKey,
    // Model names change often — always env-configurable (plan section 18).
    model: env.OPENAI_MODEL ?? "gpt-5-mini",
    baseUrl: env.OPENAI_BASE_URL ?? "https://api.openai.com",
  });
}
