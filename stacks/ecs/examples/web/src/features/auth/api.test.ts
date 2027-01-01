import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';
import { getMe } from './api';
import { server } from '../../test/server';

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
});
afterAll(() => server.close());

describe('auth API', () => {
  it('GET /api/me でログイン中のユーザを返す', async () => {
    // Arrange
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'a@example.com', role: 'admin', groups: ['dev'] }),
      ),
    );

    // Act
    const me = await getMe();

    // Assert
    expect(me).toEqual({ email: 'a@example.com', role: 'admin', groups: ['dev'] });
  });
});
