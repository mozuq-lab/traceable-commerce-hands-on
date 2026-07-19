// Order status -> Japanese label. Shared by the dashboard (DashboardView.tsx)
// and the Create Order screen (app/order/page.tsx) so the two screens can't
// drift out of sync.
export const statusLabels: Record<string, string> = {
  pending: "処理待ち",
  confirmed: "確定",
  shipped: "発送済み",
  cancelled: "キャンセル",
};
