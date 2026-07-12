// Telemetry first: the instrumentations must patch http/undici before the
// server or any fetch is created.
import { shutdownTelemetry } from "./otel.js";

import { FakeProvider } from "./provider.js";
import { makeGetOrderStatus } from "./tools.js";
import { createServer } from "./server.js";

const port = Number(process.env.ASSISTANT_PORT ?? "8082");
const graphqlUrl =
  process.env.ASSISTANT_GRAPHQL_URL ?? "http://localhost:8080/graphql";

// M12 ships the deterministic fake provider only; M13 adds LLM_PROVIDER=openai.
const server = createServer({
  provider: new FakeProvider(),
  getOrderStatus: makeGetOrderStatus(graphqlUrl),
});

server.listen(port, () => {
  console.log(
    JSON.stringify({
      level: "INFO",
      msg: "assistant server listening",
      port,
      "service.name": "commerce-assistant",
    }),
  );
});

for (const signal of ["SIGINT", "SIGTERM"] as const) {
  process.on(signal, () => {
    server.close(() => {
      void shutdownTelemetry().finally(() => process.exit(0));
    });
  });
}
