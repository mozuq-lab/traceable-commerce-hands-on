// OpenAIProvider tests run against a local stub of the Responses API —
// no key, no cost, no network (M13 acceptance: tests run without API keys).
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";

import { OpenAIProvider } from "../src/provider-openai.js";

const ORDER_ID = "0d9f7a70-1111-2222-3333-444455556666";

let server: Server;
let baseUrl: string;
let requests: Array<{ auth: string | undefined; body: any }> = [];
let nextResponse: unknown;

beforeAll(async () => {
  server = createServer((req, res) => {
    let raw = "";
    req.on("data", (c) => (raw += c));
    req.on("end", () => {
      requests.push({ auth: req.headers.authorization, body: JSON.parse(raw) });
      res.writeHead(200, { "Content-Type": "application/json" });
      res.end(JSON.stringify(nextResponse));
    });
  });
  await new Promise<void>((resolve) => server.listen(0, resolve));
  baseUrl = `http://localhost:${(server.address() as AddressInfo).port}`;
});

afterAll(() => new Promise<void>((resolve) => server.close(() => resolve())));

function newProvider() {
  requests = [];
  return new OpenAIProvider({
    apiKey: "test-key",
    model: "gpt-test",
    baseUrl,
  });
}

describe("OpenAIProvider", () => {
  it("maps a function_call output to a tool_call decision", async () => {
    nextResponse = {
      id: "resp_1",
      output: [
        {
          type: "function_call",
          call_id: "call_1",
          name: "get_order_status",
          arguments: JSON.stringify({ order_id: ORDER_ID }),
        },
      ],
      usage: { input_tokens: 42, output_tokens: 7 },
    };
    const provider = newProvider();

    const decision = await provider.decide({ question: `注文 ${ORDER_ID}` });

    expect(decision).toMatchObject({
      type: "tool_call",
      tool: "get_order_status",
      orderId: ORDER_ID,
      state: {
        callId: "call_1",
        name: "get_order_status",
        argumentsRaw: JSON.stringify({ order_id: ORDER_ID }),
      },
    });
    expect(requests[0].auth).toBe("Bearer test-key");
    expect(requests[0].body.model).toBe("gpt-test");
    expect(requests[0].body.tools[0].name).toBe("get_order_status");
    expect(provider.lastTurn?.usage).toEqual({ inputTokens: 42, outputTokens: 7 });
  });

  it("sends the full history instead of previous_response_id on turn two", async () => {
    nextResponse = {
      id: "resp_2",
      output: [
        {
          type: "message",
          content: [{ type: "output_text", text: "発送済みです。" }],
        },
      ],
    };
    const provider = newProvider();
    const question = `注文 ${ORDER_ID}`;
    const argumentsRaw = JSON.stringify({ order_id: ORDER_ID });

    const decision = await provider.decide({
      question,
      toolResult: { ok: true, orderId: ORDER_ID, status: "SHIPPED", createdAt: "2026-07-12" },
      state: { callId: "call_1", name: "get_order_status", argumentsRaw },
    });

    expect(decision).toEqual({ type: "answer", text: "発送済みです。" });
    // Stateless: no previous_response_id — OpenRouter's Responses API beta
    // rejects it. The full history is replayed instead.
    expect(requests[0].body.previous_response_id).toBeUndefined();
    expect(requests[0].body.instructions).toBeTruthy();
    expect(requests[0].body.input).toEqual([
      { role: "user", content: question },
      {
        type: "function_call",
        call_id: "call_1",
        name: "get_order_status",
        arguments: argumentsRaw,
      },
      {
        type: "function_call_output",
        call_id: "call_1",
        output: JSON.stringify({ ok: true, orderId: ORDER_ID, status: "SHIPPED", createdAt: "2026-07-12" }),
      },
    ]);
  });

  it("throws on API errors instead of fabricating an answer", async () => {
    nextResponse = { id: "x", output: [] };
    const provider = newProvider();
    await expect(provider.decide({ question: "hi" })).rejects.toThrow(
      /neither a tool call nor text/,
    );
  });
});
