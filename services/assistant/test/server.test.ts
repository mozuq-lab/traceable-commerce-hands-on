import { afterAll, beforeAll, describe, expect, it } from "vitest";
import type { AddressInfo } from "node:net";
import type { Server } from "node:http";

import { createServer } from "../src/server.js";
import { FakeProvider } from "../src/provider.js";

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
});
