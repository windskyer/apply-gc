export type Product = { id: string; name: string; face_usd: number; price_cents: number; stock: number; can_reserve: boolean; payment_qr: string };
export type AdminProduct = Product & { active: boolean; reserved: number; delivered: number; total: number };
export type Access = { id: string; access_token: string };
export type Order = { refund_status:string; refund_decision:string; id: string; email: string; product: string; quantity: number; amount_cents: number; payment_status: string; delivery_status: string; expires_at: string; review_started_at: string | null; mail_enabled: boolean; cards: string[]; payment_qr: string };
export type AdminOrder = Pick<Order, 'refund_status' | 'id' | 'email' | 'amount_cents' | 'payment_status' | 'delivery_status'> & { created_at: string; release_at: string | null; mail_status: string; archived: boolean };
export class AdminSessionExpired extends Error {}
export async function api<T>(path: string, body?: unknown, token?: string, signal?: AbortSignal): Promise<T> {
  const image = body instanceof Blob;
  const response = await fetch(path, { signal, method: body === undefined ? 'GET' : 'POST', cache: 'no-store', headers: { 'Content-Type': image ? body.type : 'application/json', ...(path.startsWith('/api/admin/') ? { 'X-GC-Admin': '1' } : token ? { Authorization: `Bearer ${token}` } : {}) }, ...(body === undefined ? {} : { body: image ? body : JSON.stringify(body) }) });
  const data = await response.json().catch(() => { throw new Error('服务暂时不可用，请稍后重试'); });
  if (response.status === 401 && path.startsWith('/api/admin/') && path !== '/api/admin/login') throw new AdminSessionExpired(data.error);
  if (!response.ok) throw new Error(data.error || '请求失败，请重试');
  return data as T;
}
export const money = (cents: number) => (cents / 100).toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
export const status = (s: string) => ({ pending: '待付款', review: '待核实', confirmed: '已收款', rejected: '未通过', expired: '已过期', delivered: '已发卡' }[s] || s);
export const message = (e: unknown) => e instanceof Error ? e.message : '操作失败，请重试';
export const date = (s: string) => new Date(s).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false });

export const deliveryStatus = (s: string) => s === 'pending' ? '待发卡' : status(s);

export const refundLabel = (s: string) => ({pending:'退款审核中',approved:'待商家退款',refunded:'已全额退款',rejected:'退款未通过'}[s] || '');
export const refundBlocked = (s: string) => ['pending','approved','refunded'].includes(s);
export type Refund = { ID:string; Email:string; Status:string; Delivery:string; Amount:number; Reason:string; Decision:string; Reference:string; Created:string };
