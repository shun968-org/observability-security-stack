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

  it('POST と PUT では本文の SHA-256 を x-amz-content-sha256 に付ける', async () => {
    // Arrange: CloudFront の OAC を Lambda の Function URL に使うためのヘッダ(ADR-0002)。
    let postHeader: string | null = null;
    let putHeader: string | null = null;
    let getHeader: string | null = null;
    server.use(
      http.post('/api/orders', ({ request }) => {
        postHeader = request.headers.get('x-amz-content-sha256');
        return HttpResponse.json({ id: 'A-001', item: 'りんご' }, { status: 201 });
      }),
      http.put('/api/users/bob@example.com/groups/dev', ({ request }) => {
        putHeader = request.headers.get('x-amz-content-sha256');
        return new HttpResponse(null, { status: 204 });
      }),
      http.get('/api/orders', ({ request }) => {
        getHeader = request.headers.get('x-amz-content-sha256');
        return HttpResponse.json({ orders: [] });
      }),
    );
    const body = JSON.stringify({ item: 'りんご' });
    const expectedBodyHash = await sha256Hex(body);
    const emptyHash = 'e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855';

    // Act
    await request('/orders', { method: 'POST', body });
    await request('/users/bob@example.com/groups/dev', { method: 'PUT' });
    await request('/orders');

    // Assert
    expect(postHeader).toBe(expectedBodyHash);
    expect(putHeader).toBe(emptyHash);
    expect(getHeader).toBeNull();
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

async function sha256Hex(text: string): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text));
  return Array.from(new Uint8Array(digest))
    .map((byte) => byte.toString(16).padStart(2, '0'))
    .join('');
}
