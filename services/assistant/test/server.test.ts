import { afterAll, beforeAll, describe, expect, it } from "vitest";
import type { AddressInfo } from "node:net";
import { createServer as createHttpStub, type Server } from "node:http";

import { createServer } from "../src/server.js";
import { FakeProvider } from "../src/provider.js";
import { OpenAIProvider } from "../src/provider-openai.js";

const ORDER_ID = "0d9f7a70-1111-2222-3333-444455556666";

let server: Server;
let baseUrl: string;

beforeAll(async () => {
  server = createServer({
    provider: new FakeProvider(),
    getOrderStatus: async () => ({
      ok: true,
      orderId: ORDER_ID,
      status: "PENDING",
      createdAt: "2026-07-12T09:00:00Z",
    }),
  });
  await new Promise<void>((resolve) => server.listen(0, resolve));
  baseUrl = `http://localhost:${(server.address() as AddressInfo).port}`;
});

afterAll(() => new Promise<void>((resolve) => server.close(() => resolve())));

describe("POST /assistant/ask", () => {
  it("answers a question with a tool call", async () => {
    const res = await fetch(`${baseUrl}/assistant/ask`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ question: `注文 ${ORDER_ID} の状態は？` }),
    });
    const body = (await res.json()) as {
      answer: string;
      tool_calls: number;
    };
    expect(res.status).toBe(200);
    expect(body.tool_calls).toBe(1);
    expect(body.answer).toContain("処理待ち");
  });

  it("rejects malformed JSON and invalid questions", async () => {
    const bad = await fetch(`${baseUrl}/assistant/ask`, {
      method: "POST",
      body: "{",
    });
    expect(bad.status).toBe(400);

    const invalid = await fetch(`${baseUrl}/assistant/ask`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ question: "" }),
    });
    expect(invalid.status).toBe(400);
  });

  it("serves healthz", async () => {
    const res = await fetch(`${baseUrl}/healthz`);
    expect(res.status).toBe(200);
  });

  it("reports the fake provider with no model or usage (B4 response contract)", async () => {
    const res = await fetch(`${baseUrl}/assistant/ask`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ question: "こんにちは" }),
    });
    const body = (await res.json()) as {
      provider: string;
      model: string | null;
      usage: { input_tokens: number; output_tokens: number } | null;
    };
    expect(body.provider).toBe("fake");
    expect(body.model).toBeNull();
    expect(body.usage).toBeNull();
  });
});

// CORS mirrors services/api/internal/transport/middleware.go's WithCORS:
// headers only for the configured origin; OPTIONS always short-circuits
// with 204 so a browser preflight never reaches the route handlers.
//
// Vary: Origin is the one exception: it is set on every response regardless
// of origin match, because a response that varies its Access-Control-Allow-*
// headers by Origin is, by definition, cacheable only per-Origin — even the
// "no CORS headers" response for a non-matching Origin would look different
// for another Origin, so a shared cache in front of this service must key on
// Origin either way.
describe("CORS", () => {
  it("sets Access-Control-Allow-Origin and Vary: Origin on ask responses from the allowed origin", async () => {
    const res = await fetch(`${baseUrl}/assistant/ask`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Origin: "http://localhost:3000" },
      body: JSON.stringify({ question: "こんにちは" }),
    });
    expect(res.headers.get("access-control-allow-origin")).toBe("http://localhost:3000");
    expect(res.headers.get("vary")).toBe("Origin");
  });

  it("sets Vary: Origin on ask responses from a non-matching origin too, without the allow-origin header", async () => {
    const res = await fetch(`${baseUrl}/assistant/ask`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Origin: "http://evil.example" },
      body: JSON.stringify({ question: "こんにちは" }),
    });
    expect(res.headers.get("access-control-allow-origin")).toBeNull();
    expect(res.headers.get("vary")).toBe("Origin");
  });

  it("answers an OPTIONS preflight with 204, the allow headers, and Vary: Origin", async () => {
    const res = await fetch(`${baseUrl}/assistant/ask`, {
      method: "OPTIONS",
      headers: { Origin: "http://localhost:3000" },
    });
    expect(res.status).toBe(204);
    expect(res.headers.get("access-control-allow-origin")).toBe("http://localhost:3000");
    expect(res.headers.get("access-control-allow-methods")).toBe("POST");
    expect(res.headers.get("access-control-allow-headers")).toBe("content-type");
    expect(res.headers.get("vary")).toBe("Origin");
  });

  it("still answers OPTIONS with 204 for a non-matching origin, but omits the CORS allow headers (Vary: Origin stays)", async () => {
    const res = await fetch(`${baseUrl}/assistant/ask`, {
      method: "OPTIONS",
      headers: { Origin: "http://evil.example" },
    });
    expect(res.status).toBe(204);
    expect(res.headers.get("access-control-allow-origin")).toBeNull();
    expect(res.headers.get("vary")).toBe("Origin");
  });

  it("uses a custom corsOrigin when the server is configured with one", async () => {
    const custom = createServer(
      {
        provider: new FakeProvider(),
        getOrderStatus: async () => ({ ok: false, reason: "error" }) as const,
      },
      "http://example.com",
    );
    await new Promise<void>((resolve) => custom.listen(0, resolve));
    const customBaseUrl = `http://localhost:${(custom.address() as AddressInfo).port}`;
    try {
      const matching = await fetch(`${customBaseUrl}/assistant/ask`, {
        method: "OPTIONS",
        headers: { Origin: "http://example.com" },
      });
      expect(matching.headers.get("access-control-allow-origin")).toBe("http://example.com");
      expect(matching.headers.get("vary")).toBe("Origin");

      const nonMatching = await fetch(`${customBaseUrl}/assistant/ask`, {
        method: "OPTIONS",
        headers: { Origin: "http://localhost:3000" },
      });
      expect(nonMatching.headers.get("access-control-allow-origin")).toBeNull();
      expect(nonMatching.headers.get("vary")).toBe("Origin");
    } finally {
      await new Promise<void>((resolve) => custom.close(() => resolve()));
    }
  });
});

describe("ask response provider metadata (openai)", () => {
  let openaiStub: Server;
  let openaiBaseUrl: string;
  let assistantServer: Server;
  let assistantBaseUrl: string;

  beforeAll(async () => {
    openaiStub = createHttpStub((req, res) => {
      let raw = "";
      req.on("data", (chunk) => {
        raw += chunk;
      });
      req.on("end", () => {
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(
          JSON.stringify({
            id: "resp_1",
            output: [
              { type: "message", content: [{ type: "output_text", text: "こんにちは、ご用件は？" }] },
            ],
            usage: { input_tokens: 12, output_tokens: 3 },
          }),
        );
      });
    });
    await new Promise<void>((resolve) => openaiStub.listen(0, resolve));
    openaiBaseUrl = `http://localhost:${(openaiStub.address() as AddressInfo).port}`;

    assistantServer = createServer({
      provider: new OpenAIProvider({ apiKey: "test-key", model: "gpt-test", baseUrl: openaiBaseUrl }),
      getOrderStatus: async () => ({ ok: false, reason: "error" }) as const,
    });
    await new Promise<void>((resolve) => assistantServer.listen(0, resolve));
    assistantBaseUrl = `http://localhost:${(assistantServer.address() as AddressInfo).port}`;
  });

  afterAll(async () => {
    await new Promise<void>((resolve) => assistantServer.close(() => resolve()));
    await new Promise<void>((resolve) => openaiStub.close(() => resolve()));
  });

  it("reports the openai provider's model and usage", async () => {
    const res = await fetch(`${assistantBaseUrl}/assistant/ask`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ question: "こんにちは" }),
    });
    const body = (await res.json()) as {
      provider: string;
      model: string | null;
      usage: { input_tokens: number; output_tokens: number } | null;
    };
    expect(body.provider).toBe("openai");
    expect(body.model).toBe("gpt-test");
    expect(body.usage).toEqual({ input_tokens: 12, output_tokens: 3 });
  });
});
