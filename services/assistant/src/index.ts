// Telemetry first: the instrumentations must patch http/undici before the
// server or any fetch is created.
import { shutdownTelemetry } from "./otel.js";

import { FakeProvider, type Provider } from "./provider.js";
import { openAIProviderFromEnv, PROMPT_VERSION } from "./provider-openai.js";
import { recorderFromEnv } from "./recorder.js";
import { makeGetOrderStatus } from "./tools.js";
import { createServer } from "./server.js";

const port = Number(process.env.ASSISTANT_PORT ?? "8082");
const graphqlUrl =
  process.env.ASSISTANT_GRAPHQL_URL ?? "http://localhost:8080/graphql";
// Browser origin allowed to call this service directly (the AI Support
// screen, plan B4/B6). Same default as the api service's CORS_ALLOWED_ORIGIN.
const corsOrigin = process.env.ASSISTANT_CORS_ORIGIN || "http://localhost:3000";

// LLM_PROVIDER=fake (default, no key) | openai (Responses API, needs
// OPENAI_API_KEY). Both sit behind the same Provider interface, so the trace
// shape and tests are identical.
let provider: Provider;
let promptVersion: string;
switch (process.env.LLM_PROVIDER ?? "fake") {
  case "openai":
    provider = openAIProviderFromEnv(process.env);
    promptVersion = PROMPT_VERSION;
    break;
  case "fake":
    provider = new FakeProvider({
      // M15 final exam (scripts/final-exam.sh): the assistant starts
      // guessing after failed tool calls. Never active in production.
      guessOnToolFailure:
        process.env.FINAL_FAULT === "assistant_guessing" &&
        process.env.APP_ENV !== "production",
    });
    promptVersion = "fake-v1";
    break;
  default:
    throw new Error(`invalid LLM_PROVIDER ${process.env.LLM_PROVIDER} (want fake or openai)`);
}

// Langfuse is optional: without keys this is a no-op recorder.
const recorder = recorderFromEnv(process.env);

const server = createServer(
  {
    provider,
    promptVersion,
    recorder,
    getOrderStatus: makeGetOrderStatus(graphqlUrl),
  },
  corsOrigin,
);

server.listen(port, () => {
  console.log(
    JSON.stringify({
      level: "INFO",
      msg: "assistant server listening",
      port,
      provider: provider.name,
      "service.name": "commerce-assistant",
    }),
  );
});

for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.on(signal, () => {
    server.close(() => {
      void recorder
        .flush()
        .catch(() => {})
        .then(() => shutdownTelemetry())
        .finally(() => process.exit(0));
    });
  });
}
