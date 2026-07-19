// Shared dashboard shapes. Both fetch modes (REST today, GraphQL from M3)
// normalize their responses into these types so the UI and the e2e tests can
// compare the two modes directly.

export type UserSummary = {
  id: string;
  name: string;
};

export type DashboardProduct = {
  id: string;
  name: string;
  priceCents: number | null;
  stock: number | null;
};

export type DashboardOrderItem = {
  quantity: number;
  product: DashboardProduct;
};

export type DashboardOrder = {
  id: string;
  status: string;
  createdAt: string;
  items: DashboardOrderItem[];
};

export type DashboardData = {
  user: { id: string; name: string; points: number };
  orders: DashboardOrder[];
};

export type DashboardMeta = {
  mode: "rest" | "graphql";
  requests: number;
  bytes: number;
  durationMs: number;
  traceId: string | null;
  // Backend SQL queries for this render (sum of X-DB-Query-Count headers).
  dbQueries: number | null;
};

export type DashboardResult = {
  data: DashboardData;
  meta: DashboardMeta;
};

// Full catalog entry (Create Order screen's product picker). Unlike
// DashboardOrderItem's product, price/stock are never null here — the list
// only ever contains products that exist in the catalog.
export type Product = {
  id: string;
  name: string;
  priceCents: number;
  stock: number;
};

// GET /rest/demo/config: non-secret runtime flags the UI displays so a
// learner can see which backend mode served their request.
export type DemoConfig = {
  inventoryMode: string;
  dataloaderEnabled: boolean;
  appEnv: string;
};
