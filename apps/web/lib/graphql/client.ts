import type {
  DashboardData,
  DashboardOrder,
  DashboardResult,
} from "../types";
import type {
  CreateOrderMutation,
  CreateOrderMutationVariables,
  UserDashboardQuery,
  UserDashboardQueryVariables,
} from "./__generated__/types";
import { CREATE_ORDER_MUTATION, USER_DASHBOARD_QUERY } from "./operations";

type GraphQLErrorShape = {
  message: string;
  extensions?: { code?: string };
};

type GraphQLOutcome<TData> = {
  data: TData | null;
  errors: GraphQLErrorShape[];
  bytes: number;
  traceId: string | null;
  dbQueries: number | null;
};

export class GraphQLRequestError extends Error {
  readonly errors: GraphQLErrorShape[];

  constructor(errors: GraphQLErrorShape[]) {
    super(errors.map((e) => e.message).join(" / ") || "GraphQL request failed");
    this.errors = errors;
  }
}

// AGENTS.md requires every network client to use a timeout. 10s matches the
// REST helpers in ../rest.ts — generous for the local api stack, still
// bounded so a hung request surfaces as an error instead of spinning forever.
const DATA_FETCH_TIMEOUT_MS = 10_000;

// A deliberately tiny GraphQL client: one POST with a named operation. The
// generated types (see codegen.ts) keep the response shape honest without a
// runtime library.
export async function graphqlRequest<TData, TVariables>(
  baseUrl: string,
  query: string,
  operationName: string,
  variables: TVariables,
  extraHeaders?: Record<string, string>,
): Promise<GraphQLOutcome<TData>> {
  const res = await fetch(`${baseUrl}/graphql`, {
    method: "POST",
    headers: { "Content-Type": "application/json", ...extraHeaders },
    body: JSON.stringify({ operationName, query, variables }),
    signal: AbortSignal.timeout(DATA_FETCH_TIMEOUT_MS),
  });
  const buf = await res.arrayBuffer();
  const text = new TextDecoder().decode(buf);
  const body = text ? JSON.parse(text) : {};
  const dbHeader = res.headers.get("X-DB-Query-Count");
  return {
    data: (body.data ?? null) as TData | null,
    errors: (body.errors ?? []) as GraphQLErrorShape[],
    bytes: buf.byteLength,
    traceId: res.headers.get("X-Trace-ID"),
    dbQueries: dbHeader === null ? null : Number(dbHeader),
  };
}

// GraphQL mode: the whole dashboard in ONE named operation. Compare with
// loadDashboardRest, which needs three requests for the same screen.
export async function loadDashboardGraphql(
  baseUrl: string,
  userId: string,
  scenario?: string,
): Promise<DashboardResult> {
  const started = performance.now();

  // 障害シナリオ (M9): APIはこのヘッダーを見て意図的な失敗や遅延を注入する。
  const headers =
    scenario && scenario !== "normal"
      ? { "X-Demo-Scenario": scenario }
      : undefined;
  const outcome = await graphqlRequest<
    UserDashboardQuery,
    UserDashboardQueryVariables
  >(baseUrl, USER_DASHBOARD_QUERY, "UserDashboard", { userId, first: 3 }, headers);

  if (outcome.errors.length > 0 || !outcome.data?.user) {
    throw new GraphQLRequestError(outcome.errors);
  }

  const user = outcome.data.user;
  const data: DashboardData = {
    user: { id: user.id, name: user.name, points: user.points },
    orders: user.orders.map(
      (o): DashboardOrder => ({
        id: o.id,
        status: o.status.toLowerCase(),
        createdAt: o.createdAt,
        items: o.items.map((item) => ({
          quantity: item.quantity,
          product: {
            id: item.product.id,
            name: item.product.name,
            priceCents: item.product.price,
            stock: item.product.stock,
          },
        })),
      }),
    ),
  };

  return {
    data,
    meta: {
      mode: "graphql",
      requests: 1,
      bytes: outcome.bytes,
      durationMs: performance.now() - started,
      traceId: outcome.traceId,
      dbQueries: outcome.dbQueries,
    },
  };
}

export type CreateOrderInput = {
  userId: string;
  items: { productId: string; quantity: number }[];
};

export type CreateOrderResult = {
  orderId: string;
  status: string;
  traceId: string | null;
  dbQueries: number | null;
  bytes: number;
};

// Create Order screen: one named mutation places an order and surfaces the
// same trace/query-count telemetry as the dashboard queries above.
export async function createOrder(
  baseUrl: string,
  input: CreateOrderInput,
  scenario?: string,
): Promise<CreateOrderResult> {
  // 障害シナリオ (M9): APIはこのヘッダーを見て意図的な失敗や遅延を注入する。
  const headers =
    scenario && scenario !== "normal"
      ? { "X-Demo-Scenario": scenario }
      : undefined;

  const outcome = await graphqlRequest<
    CreateOrderMutation,
    CreateOrderMutationVariables
  >(baseUrl, CREATE_ORDER_MUTATION, "CreateOrder", { input }, headers);

  if (outcome.errors.length > 0 || !outcome.data?.createOrder?.order) {
    throw new GraphQLRequestError(outcome.errors);
  }

  const order = outcome.data.createOrder.order;
  return {
    orderId: order.id,
    status: order.status.toLowerCase(),
    traceId: outcome.traceId,
    dbQueries: outcome.dbQueries,
    bytes: outcome.bytes,
  };
}
