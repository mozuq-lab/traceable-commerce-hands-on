"use client";

import { useEffect, useState, type SubmitEvent } from "react";

import {
  createOrder,
  GraphQLRequestError,
  type CreateOrderResult,
} from "../../lib/graphql/client";
import { listUsers, loadDemoConfig, loadProducts } from "../../lib/rest";
import { statusLabels } from "../../lib/status-labels";
import type { DemoConfig, Product, UserSummary } from "../../lib/types";
import styles from "./page.module.css";

const apiBaseUrl =
  process.env.NEXT_PUBLIC_API_BASE_URL ?? "http://localhost:8080";
const jaegerBaseUrl =
  process.env.NEXT_PUBLIC_JAEGER_UI_URL ?? "http://localhost:16686";

// Mirrors the dashboard's scenario <select> (apps/web/app/page.tsx) exactly
// so the same fault injection is available on both screens.
const SCENARIOS = [
  { value: "normal", label: "normal（注入なし）" },
  { value: "n_plus_one", label: "n_plus_one（DataLoaderを一時無効化）" },
  { value: "db_slow", label: "db_slow（商品検索を遅くする）" },
  { value: "inventory_slow", label: "inventory_slow（在庫gRPCを遅くする）" },
  { value: "inventory_error", label: "inventory_error（在庫gRPCを失敗させる）" },
  { value: "graphql_partial_error", label: "graphql_partial_error（一部フィールドを失敗させる）" },
  { value: "broken_propagation", label: "broken_propagation（在庫gRPCのトレース伝播を切断）" },
];

type OrderError = { code: string | null; message: string };

export default function OrderPage() {
  const [users, setUsers] = useState<UserSummary[]>([]);
  const [userId, setUserId] = useState("");
  const [products, setProducts] = useState<Product[]>([]);
  const [productId, setProductId] = useState("");
  const [quantity, setQuantity] = useState(1);
  const [scenario, setScenario] = useState("normal");
  const [demoConfig, setDemoConfig] = useState<DemoConfig | null>(null);
  const [result, setResult] = useState<CreateOrderResult | null>(null);
  const [loading, setLoading] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [orderError, setOrderError] = useState<OrderError | null>(null);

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
          setLoadError(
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

  useEffect(() => {
    let cancelled = false;
    loadProducts(apiBaseUrl)
      .then((list) => {
        if (!cancelled) {
          setProducts(list);
          setProductId((current) => current || (list[0]?.id ?? ""));
        }
      })
      .catch((err) => {
        if (!cancelled) {
          setLoadError(
            err instanceof Error && err.name === "TimeoutError"
              ? "商品一覧の取得がタイムアウトしました（10秒）。api サービスの応答が遅くなっている可能性があります。"
              : "商品一覧を取得できませんでした。`make up-core` と `make seed` を実行済みか確認してください。",
          );
        }
      });
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    let cancelled = false;
    loadDemoConfig(apiBaseUrl)
      .then((config) => {
        if (!cancelled) {
          setDemoConfig(config);
        }
      })
      .catch(() => {
        // Non-critical: the inventory-mode chip just stays hidden.
      });
    return () => {
      cancelled = true;
    };
  }, []);

  async function handleSubmit(e: SubmitEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!userId || !productId) {
      return;
    }
    setLoading(true);
    setOrderError(null);
    setResult(null);
    try {
      const created = await createOrder(
        apiBaseUrl,
        { userId, items: [{ productId, quantity }] },
        scenario,
      );
      setResult(created);
    } catch (err) {
      if (err instanceof GraphQLRequestError) {
        setOrderError({
          code: err.errors[0]?.extensions?.code ?? null,
          message: err.message,
        });
      } else {
        setOrderError({
          code: null,
          message: err instanceof Error ? err.message : String(err),
        });
      }
    } finally {
      setLoading(false);
    }
  }

  return (
    <main className={styles.main}>
      <h1>注文作成</h1>
      <p>
        GraphQL の <code>createOrder</code> ミューテーションで注文を作成し、
        Trace ID と障害シナリオの注入結果を確認するための学習用画面です。
      </p>

      {demoConfig && (
        <p>
          在庫モード:{" "}
          <span data-testid="inventory-mode" className={styles.chip}>
            {demoConfig.inventoryMode}
          </span>
        </p>
      )}

      {loadError && (
        <p role="alert" data-testid="load-error" className={styles.error}>
          {loadError}
        </p>
      )}

      <form onSubmit={handleSubmit}>
        <fieldset className={styles.controls}>
          <legend>障害シナリオ（学習用・本番では無効）</legend>
          <select
            data-testid="order-scenario-select"
            value={scenario}
            onChange={(e) => setScenario(e.target.value)}
          >
            {SCENARIOS.map((s) => (
              <option key={s.value} value={s.value}>
                {s.label}
              </option>
            ))}
          </select>
        </fieldset>

        <div className={styles.controls}>
          <label htmlFor="order-user-select">ユーザー:</label>{" "}
          <select
            id="order-user-select"
            data-testid="order-user-select"
            value={userId}
            onChange={(e) => setUserId(e.target.value)}
          >
            {users.map((u) => (
              <option key={u.id} value={u.id}>
                {u.name}
              </option>
            ))}
          </select>
        </div>

        <div className={styles.controls}>
          <label htmlFor="order-product-select">商品:</label>{" "}
          <select
            id="order-product-select"
            data-testid="order-product-select"
            value={productId}
            onChange={(e) => setProductId(e.target.value)}
          >
            {products.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}（{p.priceCents} cents / 在庫 {p.stock}）
              </option>
            ))}
          </select>
        </div>

        <div className={styles.controls}>
          <label htmlFor="order-qty">数量:</label>{" "}
          <input
            id="order-qty"
            data-testid="order-qty"
            type="number"
            min={1}
            value={quantity}
            onChange={(e) => setQuantity(Number(e.target.value))}
          />
        </div>

        <button
          type="submit"
          disabled={loading || !userId || !productId}
          data-testid="order-submit"
        >
          {loading ? "作成中..." : "注文を作成"}
        </button>
      </form>

      {orderError && (
        <p role="alert" data-testid="order-error" className={styles.error}>
          {orderError.code ? `[${orderError.code}] ` : ""}
          {orderError.message}
        </p>
      )}

      {result && (
        <section data-testid="order-result" className={styles.result}>
          <h2>注文結果</h2>
          <p>
            注文ID: <code>{result.orderId}</code>
          </p>
          <p>
            状態:{" "}
            <span data-testid="order-status">
              {statusLabels[result.status] ?? result.status}
            </span>
          </p>
          <p>
            Trace ID:{" "}
            <span data-testid="order-trace-id">{result.traceId ?? "—"}</span>
            {result.traceId && (
              <>
                {" "}
                <a
                  href={`${jaegerBaseUrl}/trace/${result.traceId}`}
                  target="_blank"
                  rel="noreferrer"
                  data-testid="jaeger-link"
                >
                  Jaegerで開く
                </a>
              </>
            )}
          </p>
          <p>DBクエリ数: {result.dbQueries ?? "—"}</p>
        </section>
      )}
    </main>
  );
}
