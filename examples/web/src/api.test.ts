import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';
import { ApiError, api, errorMessage } from './api';
import { server } from './test/server';

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('api クライアント', () => {
  it('GET /api/orders の一覧を返す', async () => {
    // Arrange
    server.use(
      http.get('/api/orders', () =>
        HttpResponse.json({ orders: [{ id: 'o-1', item: 'りんご' }] }),
      ),
    );

    // Act
    const orders = await api.listOrders();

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
    const created = await api.createOrder('みかん');

    // Assert
    expect(receivedBody).toEqual({ item: 'みかん' });
    expect(created).toEqual({ id: 'o-2', item: 'みかん' });
  });

  it('GET /api/me でログイン中のユーザを返す', async () => {
    // Arrange
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'a@example.com', role: 'admin', groups: ['dev'] }),
      ),
    );

    // Act
    const me = await api.me();

    // Assert
    expect(me).toEqual({ email: 'a@example.com', role: 'admin', groups: ['dev'] });
  });

  it('エラー応答では HTTP ステータスと message を持つ ApiError を投げる', async () => {
    // Arrange
    server.use(
      http.put('/api/users/bob@example.com', () =>
        HttpResponse.json({ message: '権限がありません' }, { status: 403 }),
      ),
    );

    // Act
    const promise = api.updateUserRole('bob@example.com', 'admin');

    // Assert
    await expect(promise).rejects.toBeInstanceOf(ApiError);
    await expect(promise).rejects.toMatchObject({
      status: 403,
      message: '権限がありません',
    });
  });

  it('204 No Content では undefined を返す', async () => {
    // Arrange
    server.use(
      http.delete('/api/users/bob@example.com/groups/dev', () =>
        new HttpResponse(null, { status: 204 }),
      ),
    );

    // Act
    const result = await api.removeUserGroup('bob@example.com', 'dev');

    // Assert
    expect(result).toBeUndefined();
  });

  it('JSON でないエラー応答では本文のテキストを message にする', async () => {
    // Arrange
    server.use(
      http.get('/api/orders', () => new HttpResponse('サーバーエラー', { status: 500 })),
    );

    // Act
    const promise = api.listOrders();

    // Assert
    await expect(promise).rejects.toMatchObject({ status: 500, message: 'サーバーエラー' });
  });

  it('message のない 403 には既定のメッセージを付ける', async () => {
    // Arrange
    server.use(
      http.get('/api/users', () => new HttpResponse(null, { status: 403 })),
    );

    // Act
    const promise = api.listUsers();

    // Assert
    await expect(promise).rejects.toMatchObject({ status: 403, message: '権限がありません' });
  });

  it('errorMessage は ApiError の message を返し、それ以外は汎用メッセージを返す', () => {
    // Arrange
    const apiError = new ApiError(400, '入力が不正です');
    const other = new Error('network');

    // Act
    const fromApiError = errorMessage(apiError);
    const fromOther = errorMessage(other);

    // Assert
    expect(fromApiError).toBe('入力が不正です');
    expect(fromOther).toBe('通信に失敗しました');
  });
});
