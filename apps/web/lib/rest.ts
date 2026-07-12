import type {
  DashboardData,
  DashboardOrder,
  DashboardProduct,
  DashboardResult,
  UserSummary,
} from "./types";

type FetchOutcome<T> = {
  data: T;
  bytes: number;
  traceId: string | null;
  dbQueries: number | null;
};

export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

// Reads the whole body as bytes first so the dashboard can report exactly
// how many bytes each mode transferred.
async function fetchJson<T>(
  url: string,
  headers?: Record<string, string>,
): Promise<FetchOutcome<T>> {
  const res = await fetch(url, headers ? { headers } : undefined);
  const buf = await res.arrayBuffer();
  const text = new TextDecoder().decode(buf);
  const body = text ? JSON.parse(text) : null;
  if (!res.ok) {
    const message =
      body && typeof body.error === "string" ? body.error : `HTTP ${res.status}`;
    throw new ApiError(res.status, message);
  }
  const dbHeader = res.headers.get("X-DB-Query-Count");
  return {
    data: body as T,
    bytes: buf.byteLength,
    traceId: res.headers.get("X-Trace-ID"),
    dbQueries: dbHeader === null ? null : Number(dbHeader),
  };
}

type RestUser = { id: string; name: string; email: string; points: number };
type RestOrderItem = {
  product_id: string;
  quantity: number;
  unit_price_cents: number;
};
type RestOrder = {
  id: string;
  status: string;
  created_at: string;
  items: RestOrderItem[];
};
type RestProduct = {
  id: string;
  name: string;
  price_cents: number;
  stock: number;
};

export async function listUsers(baseUrl: string): Promise<UserSummary[]> {
  const { data } = await fetchJson<{ users: UserSummary[] }>(
    `${baseUrl}/rest/users`,
  );
  return data.users;
}

// REST mode needs one request per resource: the user, their orders, then the
// products referenced by the order items. That request count is the baseline
// the GraphQL mode (M3) is compared against.
export async function loadDashboardRest(
  baseUrl: string,
  userId: string,
  scenario?: string,
): Promise<DashboardResult> {
  // 障害シナリオ (M9): APIはこのヘッダーを見て意図的な失敗や遅延を注入する。
  const headers =
    scenario && scenario !== "normal"
      ? { "X-Demo-Scenario": scenario }
      : undefined;
  const started = performance.now();
  let requests = 0;
  let bytes = 0;
  let traceId: string | null = null;
  let dbQueries: number | null = null;

  const track = <T,>(outcome: FetchOutcome<T>): T => {
    requests += 1;
    bytes += outcome.bytes;
    traceId = traceId ?? outcome.traceId;
    if (outcome.dbQueries !== null) {
      dbQueries = (dbQueries ?? 0) + outcome.dbQueries;
    }
    return outcome.data;
  };

  const user = track(
    await fetchJson<RestUser>(`${baseUrl}/rest/users/${userId}`, headers),
  );
  const { orders } = track(
    await fetchJson<{ orders: RestOrder[] }>(
      `${baseUrl}/rest/users/${userId}/orders?limit=3`,
      headers,
    ),
  );

  const productIds = [
    ...new Set(orders.flatMap((o) => o.items.map((i) => i.product_id))),
  ];
  const productsById = new Map<string, RestProduct>();
  if (productIds.length > 0) {
    const { products } = track(
      await fetchJson<{ products: RestProduct[] }>(
        `${baseUrl}/rest/products?ids=${productIds.join(",")}`,
        headers,
      ),
    );
    for (const p of products) {
      productsById.set(p.id, p);
    }
  }

  const data: DashboardData = {
    user: { id: user.id, name: user.name, points: user.points },
    orders: orders.map(
      (o): DashboardOrder => ({
        id: o.id,
        status: o.status,
        createdAt: o.created_at,
        items: o.items.map((item) => {
          const product = productsById.get(item.product_id);
          const mapped: DashboardProduct = product
            ? {
                id: product.id,
                name: product.name,
                priceCents: product.price_cents,
                stock: product.stock,
              }
            : { id: item.product_id, name: "(不明な商品)", priceCents: null, stock: null };
          return { quantity: item.quantity, product: mapped };
        }),
      }),
    ),
  };

  return {
    data,
    meta: {
      mode: "rest",
      requests,
      bytes,
      durationMs: performance.now() - started,
      traceId,
      dbQueries,
    },
  };
}
