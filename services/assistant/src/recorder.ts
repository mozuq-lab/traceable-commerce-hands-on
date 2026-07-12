// Langfuse integration behind a small Recorder interface. General APM
// (Jaeger) sees the whole system; Langfuse sees the LLM-specific view:
// generations, token usage, cost, prompt version, and quality scores. The
// OTel trace ID doubles as the Langfuse trace ID so one request can be
// followed across both UIs (M13 acceptance criteria).
import { Langfuse } from "langfuse";

import { maskSensitiveText } from "./masking.js";
import type { Scores } from "./scores.js";

export type GenerationRecord = {
  traceId: string;
  name: string;
  model: string;
  promptVersion: string;
  input: string;
  output: string;
  usage?: { inputTokens?: number; outputTokens?: number };
  durationMs: number;
};

export interface Recorder {
  generation(rec: GenerationRecord): void;
  traceMeta(traceId: string, meta: { question: string; answer: string; toolCalls: number }): void;
  scores(traceId: string, scores: Scores): void;
  feedback(traceId: string, value: number): void;
  flush(): Promise<void>;
}

// noopRecorder keeps the assistant fully functional without Langfuse keys.
export const noopRecorder: Recorder = {
  generation() {},
  traceMeta() {},
  scores() {},
  feedback() {},
  async flush() {},
};

export type LangfuseConfig = {
  publicKey: string;
  secretKey: string;
  baseUrl: string;
  // TRACE_CONTENT=false (default): no prompt/answer text leaves the process.
  // true: content is sent, but only after maskSensitiveText (G3).
  traceContent: boolean;
  environment: string;
};

export function newLangfuseRecorder(cfg: LangfuseConfig): Recorder {
  const client = new Langfuse({
    publicKey: cfg.publicKey,
    secretKey: cfg.secretKey,
    baseUrl: cfg.baseUrl,
    environment: cfg.environment,
  });

  const content = (text: string): string | undefined =>
    cfg.traceContent ? maskSensitiveText(text) : undefined;

  return {
    generation(rec) {
      const trace = client.trace({ id: rec.traceId, name: "support.answer" });
      trace.generation({
        name: rec.name,
        model: rec.model,
        input: content(rec.input),
        output: content(rec.output),
        usage:
          rec.usage &&
          ({ input: rec.usage.inputTokens, output: rec.usage.outputTokens } as never),
        metadata: { prompt_version: rec.promptVersion, duration_ms: rec.durationMs },
      });
    },
    traceMeta(traceId, meta) {
      client.trace({
        id: traceId,
        name: "support.answer",
        // Session/user stay pseudonymous in the lab; tags are bounded.
        sessionId: `lab-session`,
        tags: ["assistant", cfg.environment],
        input: content(meta.question),
        output: content(meta.answer),
        metadata: { tool_calls: meta.toolCalls },
      });
    },
    scores(traceId, scores) {
      for (const [name, value] of Object.entries(scores)) {
        client.score({ traceId, name, value });
      }
    },
    feedback(traceId, value) {
      client.score({ traceId, name: "user_feedback", value });
    },
    async flush() {
      await client.flushAsync();
    },
  };
}

export function recorderFromEnv(env: NodeJS.ProcessEnv): Recorder {
  const publicKey = env.LANGFUSE_PUBLIC_KEY;
  const secretKey = env.LANGFUSE_SECRET_KEY;
  if (!publicKey || !secretKey) {
    return noopRecorder;
  }
  return newLangfuseRecorder({
    publicKey,
    secretKey,
    baseUrl: env.LANGFUSE_BASE_URL ?? "https://cloud.langfuse.com",
    traceContent: env.TRACE_CONTENT === "true",
    environment: env.APP_ENV ?? "local",
  });
}
