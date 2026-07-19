// Minimal node:http server: POST /assistant/ask + GET /healthz. No web
// framework — two routes do not justify a dependency, and the raw server
// keeps the otelhttp-equivalent (instrumentation-http) behavior obvious.
import { createServer as createHttpServer, type Server } from "node:http";

import { answerQuestion, ValidationError, type AskDeps } from "./assistant.js";
import { noopRecorder } from "./recorder.js";

const DEFAULT_CORS_ORIGIN = "http://localhost:3000";

// CORS mirrors services/api/internal/transport/middleware.go's WithCORS: the
// browser's dev origin (env ASSISTANT_CORS_ORIGIN, default :3000) gets the
// allow headers; every OPTIONS request short-circuits with 204 regardless of
// origin, so a mismatched preflight fails fast instead of hanging. Unlike
// WithCORS, Vary: Origin here is set on every response, not just matching
// ones — see the comment at the Vary: Origin line below for why.
export function createServer(deps: AskDeps, corsOrigin: string = DEFAULT_CORS_ORIGIN): Server {
  const recorder = deps.recorder ?? noopRecorder;
  return createHttpServer((req, res) => {
    const respond = (status: number, body: unknown) => {
      res.writeHead(status, { "Content-Type": "application/json" });
      res.end(JSON.stringify(body));
    };

    // Vary: Origin applies to every response, not just origin-matching ones:
    // whether this response carries the allow-origin header at all depends
    // on the request's Origin, so any shared cache in front of this service
    // must key on Origin regardless of which branch below fires.
    res.setHeader("Vary", "Origin");
    if (req.headers.origin === corsOrigin) {
      res.setHeader("Access-Control-Allow-Origin", corsOrigin);
      res.setHeader("Access-Control-Allow-Methods", "POST");
      res.setHeader("Access-Control-Allow-Headers", "content-type");
    }
    if (req.method === "OPTIONS") {
      res.writeHead(204);
      res.end();
      return;
    }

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
              provider: result.provider,
              model: result.model,
              usage: result.usage
                ? {
                    input_tokens: result.usage.inputTokens,
                    output_tokens: result.usage.outputTokens,
                  }
                : null,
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

    // Human feedback becomes the user_feedback score in Langfuse (M13):
    // the fourth quality signal next to the automatic evals.
    if (req.method === "POST" && req.url === "/assistant/feedback") {
      let raw = "";
      req.on("data", (chunk) => {
        raw += chunk;
      });
      req.on("end", () => {
        try {
          const body = JSON.parse(raw) as { trace_id?: unknown; score?: unknown };
          if (
            typeof body.trace_id !== "string" ||
            typeof body.score !== "number" ||
            body.score < 0 ||
            body.score > 1
          ) {
            respond(400, { error: "trace_id (string) and score (0..1) are required" });
            return;
          }
          recorder.feedback(body.trace_id, body.score);
          respond(202, { status: "recorded" });
        } catch {
          respond(400, { error: "invalid JSON body" });
        }
      });
      return;
    }

    respond(404, { error: "not found" });
  });
}
