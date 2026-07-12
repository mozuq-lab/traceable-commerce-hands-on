// Minimal node:http server: POST /assistant/ask + GET /healthz. No web
// framework — two routes do not justify a dependency, and the raw server
// keeps the otelhttp-equivalent (instrumentation-http) behavior obvious.
import { createServer as createHttpServer, type Server } from "node:http";

import { answerQuestion, ValidationError, type AskDeps } from "./assistant.js";

export function createServer(deps: AskDeps): Server {
  return createHttpServer((req, res) => {
    const respond = (status: number, body: unknown) => {
      res.writeHead(status, { "Content-Type": "application/json" });
      res.end(JSON.stringify(body));
    };

    if (req.method === "GET" && req.url === "/healthz") {
      respond(200, { status: "ok" });
      return;
    }

    if (req.method === "POST" && req.url === "/assistant/ask") {
      let raw = "";
      req.on("data", (chunk) => {
        raw += chunk;
      });
      req.on("end", () => {
        void (async () => {
          let question: unknown;
          try {
            question = (JSON.parse(raw) as { question?: unknown }).question;
          } catch {
            respond(400, { error: "invalid JSON body" });
            return;
          }
          try {
            const result = await answerQuestion(deps, question);
            respond(200, {
              answer: result.answer,
              tool_calls: result.toolCalls,
              trace_id: result.traceId,
            });
          } catch (err) {
            if (err instanceof ValidationError) {
              respond(400, { error: err.message });
              return;
            }
            // Never echo internals; the span already recorded the cause.
            respond(500, { error: "internal error" });
          }
        })();
      });
      return;
    }

    respond(404, { error: "not found" });
  });
}
