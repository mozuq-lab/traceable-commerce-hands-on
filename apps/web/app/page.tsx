"use client";

import { useEffect, useState } from "react";

import DashboardView from "../components/DashboardView";
import { loadDashboardGraphql } from "../lib/graphql/client";
import { listUsers, loadDashboardRest } from "../lib/rest";
import type { DashboardResult, UserSummary } from "../lib/types";
import styles from "./page.module.css";

const apiBaseUrl =
  process.env.NEXT_PUBLIC_API_BASE_URL ?? "http://localhost:8080";

type Mode = "rest" | "graphql";

export default function Home() {
  const [users, setUsers] = useState<UserSummary[]>([]);
  const [userId, setUserId] = useState("");
  const [mode, setMode] = useState<Mode>("rest");
  const [scenario, setScenario] = useState("normal");
  const [result, setResult] = useState<DashboardResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    listUsers(apiBaseUrl)
      .then((list) => {
        if (!cancelled) {
          setUsers(list);
          setUserId((current) => current || (list[0]?.id ?? ""));
        }
      })
      .catch((err) => {
        if (!cancelled) {
          // AbortSignal.timeout aborts with a DOMException named
          // "TimeoutError" — that means a request was sent but nothing came
          // back in time, which is a different situation from the service
          // never having started, so it gets its own message.
          setError(
            err instanceof Error && err.name === "TimeoutError"
              ? "ユーザー一覧の取得がタイムアウトしました（10秒）。api サービスの応答が遅くなっている可能性があります。"
              : "ユーザー一覧を取得できませんでした。`make up-core` と `make seed` を実行済みか確認してください。",
          );
        }
      });
    return () => {
      cancelled = true;
    };
  }, []);

  async function loadDashboard() {
    if (!userId) {
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const loaded =
        mode === "graphql"
          ? await loadDashboardGraphql(apiBaseUrl, userId, scenario)
          : await loadDashboardRest(apiBaseUrl, userId, scenario);
      setResult(loaded);
    } catch (err) {
      setResult(null);
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }

  return (
    <main className={styles.main}>
      <h1>Traceable Commerce Lab</h1>
      <p>
        同じユーザーダッシュボードを REST と GraphQL
        で取得し、リクエスト数・転送量・所要時間を比較するための学習用画面です。
      </p>

      <fieldset className={styles.controls}>
        <legend>取得モード</legend>
        <label>
          <input
            type="radio"
            name="mode"
            value="rest"
            checked={mode === "rest"}
            onChange={() => setMode("rest")}
            data-testid="mode-rest"
          />
          REST
        </label>
        <label>
          <input
            type="radio"
            name="mode"
            value="graphql"
            checked={mode === "graphql"}
            onChange={() => setMode("graphql")}
            data-testid="mode-graphql"
          />
          GraphQL
        </label>
      </fieldset>

      <fieldset className={styles.controls}>
        <legend>障害シナリオ（学習用・本番では無効）</legend>
        <select
          data-testid="scenario-select"
          value={scenario}
          onChange={(e) => setScenario(e.target.value)}
        >
          <option value="normal">normal（注入なし）</option>
          <option value="n_plus_one">n_plus_one（DataLoaderを一時無効化）</option>
          <option value="db_slow">db_slow（商品検索を遅くする）</option>
          <option value="inventory_slow">inventory_slow（在庫gRPCを遅くする）</option>
          <option value="inventory_error">inventory_error（在庫gRPCを失敗させる）</option>
          <option value="graphql_partial_error">graphql_partial_error（一部フィールドを失敗させる）</option>
          <option value="broken_propagation">broken_propagation（在庫gRPCのトレース伝播を切断）</option>
        </select>
      </fieldset>

      <div className={styles.controls}>
        <label htmlFor="user-select">ユーザー:</label>{" "}
        <select
          id="user-select"
          data-testid="user-select"
          value={userId}
          onChange={(e) => setUserId(e.target.value)}
        >
          {users.map((u) => (
            <option key={u.id} value={u.id}>
              {u.name}
            </option>
          ))}
        </select>{" "}
        <button
          type="button"
          onClick={loadDashboard}
          disabled={loading || !userId}
          data-testid="load-dashboard"
        >
          {loading ? "取得中..." : "ダッシュボードを表示"}
        </button>
      </div>

      {error && (
        <p role="alert" data-testid="error" className={styles.error}>
          {error}
        </p>
      )}

      {result && <DashboardView result={result} />}
    </main>
  );
}
