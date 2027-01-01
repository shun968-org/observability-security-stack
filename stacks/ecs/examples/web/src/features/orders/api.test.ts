import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';
import { createOrder, listOrders } from './api';
import { server } from '../../test/server';

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
});
afterAll(() => server.close());

describe('orders API', () => {
  it('GET /api/orders の一覧を返す', async () => {
    // Arrange
    server.use(
      http.get('/api/orders', () =>
        HttpResponse.json({ orders: [{ id: 'o-1', item: 'りんご' }] }),
      ),
    );

    // Act
    const orders = await listOrders();

    // Assert
    expect(orders).toEqual([{ id: 'o-1', item: 'りんご' }]);
  });

  it('POST /api/orders で JSON を送り、作成された注文を返す', async () => {
    // Arrange
    let receivedBody: unknown;
    server.use(
      http.post('/api/orders', async ({ request }) => {
        receivedBody = await request.json();
        return HttpResponse.json({ id: 'o-2', item: 'みかん' }, { status: 201 });
      }),
    );

    // Act
    const created = await createOrder('みかん');

    // Assert
    expect(receivedBody).toEqual({ item: 'みかん' });
    expect(created).toEqual({ id: 'o-2', item: 'みかん' });
  });
});
