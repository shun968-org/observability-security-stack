import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import {
  ApiError,
  NetworkError,
  REQUEST_TIMEOUT_MS,
  TimeoutError,
  errorMessage,
  request,
  toErrorState,
} from './client';
import { server } from '../test/server';

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
  vi.useRealTimers();
});
afterAll(() => server.close());

describe('api クライアント', () => {
  it('API の呼び出しに W3C Trace Context の traceparent ヘッダーを付ける', async () => {
    // Arrange
    let received: string | null = null;
    server.use(
      http.get('/api/me', ({ request }) => {
        received = request.headers.get('traceparent');
        return HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: [] });
      }),
    );

    // Act
    await request('/me');

    // Assert
    expect(received).toMatch(/^00-[0-9a-f]{32}-[0-9a-f]{16}-01$/);
  });

  it('エラー応答では HTTP ステータスと message を持つ ApiError を投げる', async () => {
    // Arrange
    server.use(
      http.put('/api/users/bob@example.com', () =>
        HttpResponse.json({ message: '権限がありません' }, { status: 403 }),
      ),
    );

    // Act
    const promise = request('/users/bob@example.com', {
      method: 'PUT',
      body: JSON.stringify({ role: 'admin' }),
    });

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
    const result = await request('/users/bob@example.com/groups/dev', { method: 'DELETE' });

    // Assert
    expect(result).toBeUndefined();
  });

  it('Content-Type が JSON でないエラー応答は本文を表示せず汎用メッセージにする', async () => {
    // Arrange
    server.use(
      http.get('/api/orders', () =>
        new HttpResponse('<html><body>502 Bad Gateway</body></html>', {
          status: 502,
          headers: { 'Content-Type': 'text/html' },
        }),
      ),
    );

    // Act
    const promise = request('/orders');

    // Assert
    await expect(promise).rejects.toMatchObject({
      status: 502,
      message: 'サーバーでエラーが発生しました',
    });
  });

  it('message のない 403 には既定のメッセージを付ける', async () => {
    // Arrange
    server.use(http.get('/api/users', () => new HttpResponse(null, { status: 403 })));

    // Act
    const promise = request('/users');

    // Assert
    await expect(promise).rejects.toMatchObject({ status: 403, message: '権限がありません' });
  });

  it('応答がないときはタイムアウトして TimeoutError を投げる', async () => {
    // Arrange
    vi.useFakeTimers();
    server.use(
      http.get('/api/orders', async () => {
        await new Promise(() => {});
        return HttpResponse.json({ orders: [] });
      }),
    );

    // Act
    const promise = request('/orders');
    const assertion = expect(promise).rejects.toBeInstanceOf(TimeoutError);
    await vi.advanceTimersByTimeAsync(REQUEST_TIMEOUT_MS);

    // Assert
    await assertion;
    await expect(promise).rejects.toMatchObject({
      message: '応答がありません。再試行してください',
    });
  });

  it('通信できないときは NetworkError を投げる', async () => {
    // Arrange
    server.use(http.get('/api/orders', () => HttpResponse.error()));

    // Act
    const promise = request('/orders');

    // Assert
    await expect(promise).rejects.toBeInstanceOf(NetworkError);
    await expect(promise).rejects.toMatchObject({
      message: 'ネットワークに接続できません。接続を確認して再試行してください',
    });
  });

  it('errorMessage はエラーの種類に応じたメッセージを返す', () => {
    // Arrange
    const apiError = new ApiError(400, '入力が不正です');
    const unauthorized = new ApiError(401, '認証が必要です');
    const timeout = new TimeoutError();
    const network = new NetworkError();
    const other = new Error('unknown');

    // Act
    const fromApiError = errorMessage(apiError);
    const fromUnauthorized = errorMessage(unauthorized);
    const fromTimeout = errorMessage(timeout);
    const fromNetwork = errorMessage(network);
    const fromOther = errorMessage(other);

    // Assert
    expect(fromApiError).toBe('入力が不正です');
    expect(fromUnauthorized).toBe('セッションが切れました。再ログインしてください');
    expect(fromTimeout).toBe('応答がありません。再試行してください');
    expect(fromNetwork).toBe('ネットワークに接続できません。接続を確認して再試行してください');
    expect(fromOther).toBe('通信に失敗しました');
  });

  it('toErrorState はステータスとメッセージをまとめる', () => {
    // Arrange
    const apiError = new ApiError(401, '認証が必要です');

    // Act
    const state = toErrorState(apiError);

    // Assert
    expect(state).toEqual({
      status: 401,
      message: 'セッションが切れました。再ログインしてください',
    });
  });
});
