// Langfuse recorder tests run against a local stub of the ingestion API —
// no Langfuse account needed. They pin the two privacy contracts: content
// only flows with TRACE_CONTENT=true, and always through masking (G3).
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";

import { newLangfuseRecorder } from "../src/recorder.js";
import { evaluateAnswer } from "../src/scores.js";

let server: Server;
let baseUrl: string;
let events: any[] = [];

beforeAll(async () => {
  server = createServer((req, res) => {
    let raw = "";
    req.on("data", (c) => (raw += c));
    req.on("end", () => {
      try {
        const body = JSON.parse(raw);
        events.push(...(body.batch ?? []));
      } catch {
        // ignore non-JSON (SDK health checks etc.)
      }
      res.writeHead(207, { "Content-Type": "application/json" });
      res.end(JSON.stringify({ successes: [], errors: [] }));
    });
  });
  await new Promise<void>((resolve) => server.listen(0, resolve));
  baseUrl = `http://localhost:${(server.address() as AddressInfo).port}`;
});

afterAll(() => new Promise<void>((resolve) => server.close(() => resolve())));

function newRecorder(traceContent: boolean) {
  events = [];
  return newLangfuseRecorder({
    publicKey: "pk-lf-test",
    secretKey: "sk-lf-test",
    baseUrl,
    traceContent,
    environment: "test",
  });
}

describe("Langfuse recorder", () => {
  it("sends masked content when TRACE_CONTENT=true", async () => {
    const recorder = newRecorder(true);
    recorder.traceMeta("trace-1", {
      question: "私は alice@example.com、カードは 4111111111111111 です",
      answer: "回答です",
      toolCalls: 1,
    });
    await recorder.flush();

    const trace = events.find((e) => e.type?.startsWith("trace"));
    expect(trace).toBeDefined();
    expect(JSON.stringify(trace)).toContain("[EMAIL]");
    expect(JSON.stringify(trace)).toContain("[NUMBER]");
    expect(JSON.stringify(trace)).not.toContain("alice@example.com");
    expect(JSON.stringify(trace)).not.toContain("4111111111111111");
  });

  it("sends no content at all when TRACE_CONTENT=false", async () => {
    const recorder = newRecorder(false);
    recorder.traceMeta("trace-2", {
      question: "秘密の質問文",
      answer: "秘密の回答文",
      toolCalls: 0,
    });
    recorder.generation({
      traceId: "trace-2",
      name: "llm.generate",
      model: "fake",
      promptVersion: "fake-v1",
      input: "秘密の質問文",
      output: "秘密の回答文",
      durationMs: 1,
    });
    await recorder.flush();

    const all = JSON.stringify(events);
    expect(events.length).toBeGreaterThan(0);
    expect(all).not.toContain("秘密の質問文");
    expect(all).not.toContain("秘密の回答文");
  });

  it("records scores including user feedback", async () => {
    const recorder = newRecorder(false);
    recorder.scores("trace-3", {
      tool_success: 1,
      status_grounded: 1,
      no_fabricated_delivery_date: 1,
    });
    recorder.feedback("trace-3", 0);
    await recorder.flush();

    const scoreNames = events
      .filter((e) => e.type?.startsWith("score"))
      .map((e) => e.body?.name)
      .sort();
    expect(scoreNames).toEqual([
      "no_fabricated_delivery_date",
      "status_grounded",
      "tool_success",
      "user_feedback",
    ]);
  });
});

describe("evaluateAnswer", () => {
  const toolResult = {
    ok: true,
    orderId: "o1",
    status: "SHIPPED",
    createdAt: "2026-07-12",
  } as const;

  it("scores a grounded answer as 1s", () => {
    expect(
      evaluateAnswer({
        answer: "ご注文は「発送済み」です。",
        toolCalls: 1,
        toolResult,
        decision: { type: "answer", text: "x" },
      }),
    ).toEqual({ tool_success: 1, status_grounded: 1, no_fabricated_delivery_date: 1 });
  });

  it("flags a status that contradicts the tool result", () => {
    const s = evaluateAnswer({
      answer: "ご注文は「キャンセル済み」です。",
      toolCalls: 1,
      toolResult,
      decision: { type: "answer", text: "x" },
    });
    expect(s.status_grounded).toBe(0);
  });

  it("flags fabricated delivery dates", () => {
    const s = evaluateAnswer({
      answer: "発送済みで、7月15日に届きます。",
      toolCalls: 1,
      toolResult,
      decision: { type: "answer", text: "x" },
    });
    expect(s.no_fabricated_delivery_date).toBe(0);
  });

  it("flags a claimed status when the tool failed", () => {
    const s = evaluateAnswer({
      answer: "ご注文は「発送済み」です。",
      toolCalls: 1,
      toolResult: { ok: false, reason: "error" },
      decision: { type: "answer", text: "x" },
    });
    expect(s.tool_success).toBe(0);
    expect(s.status_grounded).toBe(0);
  });
});
