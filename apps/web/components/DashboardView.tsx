import type { DashboardResult } from "../lib/types";
import styles from "./DashboardView.module.css";

const jaegerBaseUrl =
  process.env.NEXT_PUBLIC_JAEGER_UI_URL ?? "http://localhost:16686";

const statusLabels: Record<string, string> = {
  pending: "処理待ち",
  confirmed: "確定",
  shipped: "発送済み",
  cancelled: "キャンセル",
};

function formatYen(cents: number | null): string {
  if (cents === null) {
    return "—";
  }
  // Seed prices are stored in cents; the lab UI displays the raw integer
  // with its unit to avoid pretending this is real currency conversion.
  return `${cents} cents`;
}

export default function DashboardView({ result }: { result: DashboardResult }) {
  const { data, meta } = result;
  return (
    <section className={styles.root}>
      <h2>計測結果</h2>
      <table className={styles.metrics}>
        <tbody>
          <tr>
            <th>取得モード</th>
            <td data-testid="metric-mode">{meta.mode === "rest" ? "REST" : "GraphQL"}</td>
          </tr>
          <tr>
            <th>HTTPリクエスト数</th>
            <td data-testid="metric-requests">{meta.requests}</td>
          </tr>
          <tr>
            <th>合計バイト数</th>
            <td data-testid="metric-bytes">{meta.bytes}</td>
          </tr>
          <tr>
            <th>所要時間</th>
            <td data-testid="metric-duration">{Math.round(meta.durationMs)} ms</td>
          </tr>
          <tr>
            <th>DBクエリ数</th>
            <td data-testid="metric-db-queries">{meta.dbQueries ?? "—"}</td>
          </tr>
          <tr>
            <th>Trace ID</th>
            <td>
              <span data-testid="metric-trace-id">{meta.traceId ?? "—"}</span>
              {meta.traceId && (
                <>
                  {" "}
                  <a
                    href={`${jaegerBaseUrl}/trace/${meta.traceId}`}
                    target="_blank"
                    rel="noreferrer"
                    data-testid="jaeger-link"
                  >
                    Jaegerで開く
                  </a>
                </>
              )}
            </td>
          </tr>
        </tbody>
      </table>

      <h2>ダッシュボード</h2>
      <p>
        <span data-testid="user-name">{data.user.name}</span> さん / 保有ポイント:{" "}
        <span data-testid="user-points">{data.user.points}</span>
      </p>

      <h3>直近の注文（最大3件）</h3>
      {data.orders.length === 0 ? (
        <p>注文はまだありません。</p>
      ) : (
        data.orders.map((order) => (
          <article key={order.id} className={styles.order} data-testid="order">
            <p>
              注文 <code>{order.id.slice(0, 8)}</code> / 状態:{" "}
              {statusLabels[order.status] ?? order.status} /{" "}
              {new Date(order.createdAt).toLocaleString("ja-JP")}
            </p>
            <table className={styles.items}>
              <thead>
                <tr>
                  <th>商品名</th>
                  <th>数量</th>
                  <th>価格</th>
                  <th>在庫状況</th>
                </tr>
              </thead>
              <tbody>
                {order.items.map((item) => (
                  <tr key={`${order.id}-${item.product.id}`} data-testid="order-item">
                    <td>{item.product.name}</td>
                    <td>{item.quantity}</td>
                    <td>{formatYen(item.product.priceCents)}</td>
                    <td data-testid="item-stock">
                      {item.product.stock === null ? "不明" : `残り ${item.product.stock}`}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </article>
        ))
      )}
    </section>
  );
}
