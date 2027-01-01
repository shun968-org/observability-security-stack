// 注文の API 呼び出し。
import { request } from '../../api/client';

export interface Order {
  id: string;
  item: string;
}

export async function listOrders(): Promise<Order[]> {
  const body = await request<{ orders: Order[] }>('/orders');
  return body.orders;
}

export function createOrder(item: string): Promise<Order> {
  return request<Order>('/orders', { method: 'POST', body: JSON.stringify({ item }) });
}
