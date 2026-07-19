"use client";

import { useState, type SubmitEvent } from "react";

import styles from "./page.module.css";

const assistantBaseUrl =
  process.env.NEXT_PUBLIC_ASSISTANT_BASE_URL ?? "http://localhost:8082";
const jaegerBaseUrl =
  process.env.NEXT_PUBLIC_JAEGER_UI_URL ?? "http://localhost:16686";
const langfuseBaseUrl =
  process.env.NEXT_PUBLIC_LANGFUSE_BASE_URL ?? "https://cloud.langfuse.com";

// Truthful placeholders for fields the B4 contract types as optional/nullable
// (services/assistant/src/server.ts): usage is always null for the fake
// provider (no token accounting to report), and trace_id is typed
// string|null even though today's implementation always attaches a span —
// this UI still has to make a real decision for the null case.
const NO_USAGE_TEXT = "—（このプロバイダでは使用量を取得できません）";
const NO_TRACE_TEXT = "トレースIDなし（トレーシングが有効になっていない可能性があります）";

// POST /assistant/ask response shape (B4). tool_calls is always a count
// (0 when the provider answers directly), model/usage are null for the fake
// provider and populated once an OpenAI turn runs.
type AskResponse = {
  answer: string;
  tool_calls: number;
  trace_id: string | null;
  provider: string;
  model: string | null;
  usage: { input_tokens: number; output_tokens: number } | null;
};

// AGENTS.md requires every network client to use a timeout. The upstream LLM
// call alone may take up to ~30s (the assistant's own provider timeout, see
// services/assistant/src/server.ts), so the browser waits twice that long
// before giving up on a slow-but-healthy answer.
const ASSISTANT_TIMEOUT_MS = 60_000;

async function askAssistant(question: string): Promise<AskResponse> {
  const res = await fetch(`${assistantBaseUrl}/assistant/ask`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ question }),
    signal: AbortSignal.timeout(ASSISTANT_TIMEOUT_MS),
  });
  const text = await res.text();
  const body = text ? JSON.parse(text) : null;
  if (!res.ok) {
    const message =
      body && typeof body.error === "string" ? body.error : `HTTP ${res.status}`;
    throw new Error(message);
  }
  return body as AskResponse;
}

export default function SupportPage() {
  const [question, setQuestion] = useState("");
  const [result, setResult] = useState<AskResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleSubmit(e: SubmitEvent<HTMLFormElement>) {
    e.preventDefault();
    const trimmed = question.trim();
    if (!trimmed) {
      return;
    }
    setLoading(true);
    setError(null);
    setResult(null);
    try {
      const answer = await askAssistant(trimmed);
      setResult(answer);
    } catch (err) {
      // fetch failure (assistant service not running) is a TypeError from
      // fetch itself. A request that was sent but never answered instead
      // aborts with a DOMException named "TimeoutError" (AbortSignal.timeout)
      // — that is not the same situation as the service never having
      // started, so it gets its own truthful message instead of the
      // "起動しているか確認" hint below.
      const isTimeout = err instanceof Error && err.name === "TimeoutError";
      const message = err instanceof Error ? err.message : String(err);
      setError(
        isTimeout
          ? `AIサポートサービスへの問い合わせがタイムアウトしました（${ASSISTANT_TIMEOUT_MS / 1000}秒）。LLM呼び出しに時間がかかっている可能性があります。しばらく待って再試行してください。`
          : `AIサポートサービスへの問い合わせに失敗しました（${message}）。assistant サービス（\`make up-core\`）が起動しているか確認してください。`,
      );
    } finally {
      setLoading(false);
    }
  }

  return (
    <main className={styles.main}>
      <h1>AIサポート</h1>
      <p>
        assistant サービスに質問し、tool calling による注文状態確認・回答・
        Trace ID を確認するための学習用画面です。
      </p>

      <form onSubmit={handleSubmit}>
        <div className={styles.controls}>
          <label htmlFor="support-question-input">質問:</label>
          <textarea
            id="support-question-input"
            data-testid="support-question"
            value={question}
            onChange={(e) => setQuestion(e.target.value)}
            rows={4}
            placeholder="例: 注文 <注文ID> の状態は？"
          />
        </div>

        <button
          type="submit"
          disabled={loading || !question.trim()}
          data-testid="support-submit"
        >
          {loading ? "問い合わせ中..." : "質問する"}
        </button>
      </form>

      {error && (
        <p role="alert" data-testid="support-error" className={styles.error}>
          {error}
        </p>
      )}

      {result && (
        <section data-testid="support-result" className={styles.result}>
          <h2>回答</h2>
          <p data-testid="support-answer">{result.answer}</p>

          <p>
            ツール呼び出し回数:{" "}
            <span data-testid="support-tool-calls">{result.tool_calls}</span>
          </p>

          <p>
            provider:{" "}
            <span data-testid="support-provider" className={styles.chip}>
              {result.provider}
            </span>
            {result.model && (
              <>
                {" "}
                / model: <code>{result.model}</code>
              </>
            )}
          </p>

          <p>
            トークン使用量:{" "}
            {result.usage ? (
              <span data-testid="support-usage">
                input {result.usage.input_tokens} / output{" "}
                {result.usage.output_tokens}
              </span>
            ) : (
              <span data-testid="support-usage">{NO_USAGE_TEXT}</span>
            )}
          </p>

          <p>
            Trace ID:{" "}
            {result.trace_id ? (
              <span data-testid="support-trace-id">{result.trace_id}</span>
            ) : (
              <span data-testid="support-trace-id">{NO_TRACE_TEXT}</span>
            )}
          </p>

          {result.trace_id && (
            <p className={styles.note}>
              <a
                href={`${jaegerBaseUrl}/trace/${result.trace_id}`}
                target="_blank"
                rel="noreferrer"
                data-testid="jaeger-link"
              >
                Jaegerで開く
              </a>
              {" ／ "}
              <a
                href={langfuseBaseUrl}
                target="_blank"
                rel="noreferrer"
                data-testid="langfuse-link"
              >
                Langfuseを開く
              </a>
              <br />
              Langfuse では OTel の Trace ID がそのまま Langfuse の Trace ID
              になる（ch08）。Langfuse 側でこのTrace IDで検索するとよい。
            </p>
          )}
        </section>
      )}
    </main>
  );
}
