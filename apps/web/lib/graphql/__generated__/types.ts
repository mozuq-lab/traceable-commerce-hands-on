/** Internal type. DO NOT USE DIRECTLY. */
type Exact<T extends { [key: string]: unknown }> = { [K in keyof T]: T[K] };
/** Internal type. DO NOT USE DIRECTLY. */
export type Incremental<T> = T | { [P in keyof T]?: P extends ' $fragmentName' | '__typename' ? T[P] : never };
export type CreateOrderInput = {
  items: Array<CreateOrderItemInput>;
  userId: string | number;
};

export type CreateOrderItemInput = {
  productId: string | number;
  quantity: number;
};

export type OrderStatus =
  | 'CANCELLED'
  | 'CONFIRMED'
  | 'PENDING'
  | 'SHIPPED';

export type UserDashboardQueryVariables = Exact<{
  userId: string | number;
  first?: number | null | undefined;
}>;


export type UserDashboardQuery = { user: { id: string, name: string, points: number, orders: Array<{ id: string, status: OrderStatus, createdAt: string, items: Array<{ quantity: number, product: { id: string, name: string, price: number, stock: number } }> }> } | null };

export type CreateOrderMutationVariables = Exact<{
  input: CreateOrderInput;
}>;


export type CreateOrderMutation = { createOrder: { order: { id: string, status: OrderStatus, createdAt: string, items: Array<{ quantity: number, unitPrice: number }> } } };
