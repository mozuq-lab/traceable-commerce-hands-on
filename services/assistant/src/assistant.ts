// Orchestrates one support question: validate → provider → (tool) → answer,
// under the stable business span support.answer (plan 11.2). Prompt and
// answer text are deliberately NOT recorded on spans or logs — content
// tracing is an explicit M13 opt-in (TRACE_CONTENT).
import { SpanStatusCode, trace } from "@opentelemetry/api";

import type { Provider, ProviderDecision } from "./provider.js";
import type { GetOrderStatus } from "./tools.js";

const tracer = trace.getTracer("traceable-commerce/services/assistant");

export type AskDeps = {
  provider: Provider;
  getOrderStatus: GetOrderStatus;
};

export type AskResult = {
  answer: string;
  toolCalls: number;
  traceId: string | null;
};

export class ValidationError extends Error {}

export async function answerQuestion(
  deps: AskDeps,
  question: unknown,
): Promise<AskResult> {
  return tracer.startActiveSpan("support.answer", async (span) => {
    span.setAttribute("app.operation", "support.answer");
    span.setAttribute("app.module", "support");
    span.setAttribute("llm.provider", deps.provider.name);
    let toolCalls = 0;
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

      let decision = await generate(deps.provider, { question: validated });

      if (decision.type === "tool_call") {
        toolCalls += 1;
        const { orderId } = decision;
        const toolResult = await tracer.startActiveSpan(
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
        decision = await generate(deps.provider, {
          question: validated,
          toolResult,
        });
      }

      if (decision.type !== "answer") {
        throw new Error("provider requested more than one tool round");
      }

      span.setAttribute("assistant.tool_calls", toolCalls);
      return {
        answer: decision.text,
        toolCalls,
        traceId: span.spanContext().traceId ?? null,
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

type GenerateInput = Parameters<Provider["decide"]>[0];

// llm.generate wraps each provider turn — with the fake provider it is
// instantaneous, but the span structure already matches what M13's real LLM
// calls will look like in Jaeger/Langfuse.
async function generate(
  provider: Provider,
  input: GenerateInput,
): Promise<ProviderDecision> {
  return tracer.startActiveSpan("llm.generate", async (span) => {
    try {
      span.setAttribute("llm.provider", provider.name);
      const decision = await provider.decide(input);
      span.setAttribute("llm.decision", decision.type);
      return decision;
    } finally {
      span.end();
    }
  });
}
