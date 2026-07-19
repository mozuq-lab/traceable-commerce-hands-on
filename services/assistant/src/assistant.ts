// Orchestrates one support question: validate → provider → (tool) → answer,
// under the stable business span support.answer (plan 11.2). Prompt and
// answer text are deliberately NOT recorded on spans or logs; when Langfuse
// is configured, content flows there only with TRACE_CONTENT=true and only
// through the masking function (G3).
import { SpanStatusCode, trace } from "@opentelemetry/api";

import type { Provider, ProviderDecision, ToolResult } from "./provider.js";
import type { GetOrderStatus } from "./tools.js";
import { noopRecorder, type Recorder } from "./recorder.js";
import { evaluateAnswer } from "./scores.js";

const tracer = trace.getTracer("traceable-commerce/services/assistant");

export type AskDeps = {
  provider: Provider;
  getOrderStatus: GetOrderStatus;
  recorder?: Recorder;
  promptVersion?: string;
};

export type AskResult = {
  answer: string;
  toolCalls: number;
  traceId: string | null;
  // Metadata for the UI's provider/usage chip (plan B4/B6). fake never sets
  // model/usage; openai's provider.lastTurn supplies both after a turn.
  provider: string;
  model: string | null;
  usage: { inputTokens: number; outputTokens: number } | null;
};

export class ValidationError extends Error {}

export async function answerQuestion(
  deps: AskDeps,
  question: unknown,
): Promise<AskResult> {
  const recorder = deps.recorder ?? noopRecorder;
  const promptVersion = deps.promptVersion ?? "fake-v1";

  return tracer.startActiveSpan("support.answer", async (span) => {
    span.setAttribute("app.operation", "support.answer");
    span.setAttribute("app.module", "support");
    span.setAttribute("llm.provider", deps.provider.name);
    const traceId = span.spanContext().traceId;
    let toolCalls = 0;
    let toolResult: ToolResult | undefined;
    try {
      const validated = await tracer.startActiveSpan(
        "input.validate",
        async (vspan) => {
          try {
            if (typeof question !== "string" || question.trim() === "") {
              throw new ValidationError("question must be a non-empty string");
            }
            if (question.length > 2000) {
              throw new ValidationError("question is too long");
            }
            return question.trim();
          } finally {
            vspan.end();
          }
        },
      );

      let decision = await generate(deps, recorder, promptVersion, traceId, {
        input: validated,
        request: { question: validated },
      });

      if (decision.type === "tool_call") {
        toolCalls += 1;
        const { orderId, state } = decision;
        toolResult = await tracer.startActiveSpan(
          "tool.get_order_status",
          async (tspan) => {
            try {
              const result = await deps.getOrderStatus(orderId);
              tspan.setAttribute("tool.ok", result.ok);
              if (!result.ok) {
                tspan.setStatus({ code: SpanStatusCode.ERROR, message: result.reason });
              }
              return result;
            } finally {
              tspan.end();
            }
          },
        );
        decision = await generate(deps, recorder, promptVersion, traceId, {
          input: JSON.stringify(toolResult),
          request: { question: validated, toolResult, state },
        });
      }

      if (decision.type !== "answer") {
        throw new Error("provider requested more than one tool round");
      }

      span.setAttribute("assistant.tool_calls", toolCalls);
      recorder.traceMeta(traceId, {
        question: validated,
        answer: decision.text,
        toolCalls,
      });
      recorder.scores(
        traceId,
        evaluateAnswer({ answer: decision.text, toolCalls, toolResult, decision }),
      );
      // provider.lastTurn (when the provider has one) reflects whichever
      // generate() call produced this answer — turn two after a tool call,
      // turn one otherwise — since decide() overwrites it every call.
      const turn = lastTurnInfo(deps.provider);
      const usage =
        typeof turn?.usage?.inputTokens === "number" &&
        typeof turn?.usage?.outputTokens === "number"
          ? { inputTokens: turn.usage.inputTokens, outputTokens: turn.usage.outputTokens }
          : null;
      return {
        answer: decision.text,
        toolCalls,
        traceId,
        provider: deps.provider.name,
        model: turn?.model ?? null,
        usage,
      };
    } catch (err) {
      span.recordException(err as Error);
      span.setStatus({ code: SpanStatusCode.ERROR, message: "support answer failed" });
      throw err;
    } finally {
      span.end();
    }
  });
}

type GenerateArgs = {
  input: string;
  request: Parameters<Provider["decide"]>[0];
};

// llm.generate wraps each provider turn. Span attributes stay content-free;
// the (masked, opt-in) content goes to Langfuse via the recorder.
async function generate(
  deps: AskDeps,
  recorder: Recorder,
  promptVersion: string,
  traceId: string,
  args: GenerateArgs,
): Promise<ProviderDecision> {
  return tracer.startActiveSpan("llm.generate", async (span) => {
    const started = Date.now();
    try {
      span.setAttribute("llm.provider", deps.provider.name);
      const decision = await deps.provider.decide(args.request);
      span.setAttribute("llm.decision", decision.type);

      const turn = lastTurnInfo(deps.provider);
      if (turn?.model) {
        span.setAttribute("llm.model", turn.model);
      }
      recorder.generation({
        traceId,
        name: "llm.generate",
        model: turn?.model ?? deps.provider.name,
        promptVersion,
        input: args.input,
        output: decision.type === "answer" ? decision.text : `tool_call:${decision.tool}`,
        usage: turn?.usage,
        durationMs: Date.now() - started,
      });
      return decision;
    } finally {
      span.end();
    }
  });
}

function lastTurnInfo(
  provider: Provider,
): { model: string; usage?: { inputTokens?: number; outputTokens?: number } } | null {
  if ("lastTurn" in provider) {
    return (provider as { lastTurn: { model: string; usage?: { inputTokens?: number; outputTokens?: number } } | null }).lastTurn;
  }
  return null;
}
