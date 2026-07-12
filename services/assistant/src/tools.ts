// The assistant's single tool: order status lookup over the GraphQL API.
// The undici instrumentation injects the W3C traceparent header into this
// fetch automatically, so the GraphQL processing joins the support.answer
// trace (M12 acceptance criteria).
import type { ToolResult } from "./provider.js";

const ORDER_STATUS_QUERY = /* GraphQL */ `
  query OrderStatus($id: ID!) {
    order(id: $id) {
      id
      status
      createdAt
    }
  }
`;

export type GetOrderStatus = (orderId: string) => Promise<ToolResult>;

export function makeGetOrderStatus(graphqlUrl: string): GetOrderStatus {
  return async (orderId: string): Promise<ToolResult> => {
    try {
      const res = await fetch(graphqlUrl, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          operationName: "OrderStatus",
          query: ORDER_STATUS_QUERY,
          variables: { id: orderId },
        }),
        signal: AbortSignal.timeout(5000),
      });
      const body = (await res.json()) as {
        data?: { order?: { id: string; status: string; createdAt: string } | null };
        errors?: Array<{ extensions?: { code?: string } }>;
      };
      if (body.errors?.some((e) => e.extensions?.code === "NOT_FOUND")) {
        return { ok: false, reason: "not_found" };
      }
      const order = body.data?.order;
      if (!res.ok || !order) {
        return { ok: false, reason: "error" };
      }
      return {
        ok: true,
        orderId: order.id,
        status: order.status,
        createdAt: order.createdAt,
      };
    } catch {
      return { ok: false, reason: "error" };
    }
  };
}
