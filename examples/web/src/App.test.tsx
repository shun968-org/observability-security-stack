import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { App } from './App';
import { server } from './test/server';

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('App', () => {
  it('/api/me の内容をヘッダーに表示し、タブでユーザ管理に切り替えられる', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: ['dev'] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
      http.get('/api/users', () =>
        HttpResponse.json({
          users: [{ email: 'bob@example.com', role: 'viewer', groups: [] }],
        }),
      ),
    );
    render(<App />);

    // Act
    expect(await screen.findByText('admin@example.com')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'ユーザ管理' }));

    // Assert
    expect(await screen.findByText('bob@example.com')).toBeInTheDocument();
    expect(screen.getByText('ロール: 管理者')).toBeInTheDocument();
  });

  it('/api/me の取得に失敗したらエラーメッセージを表示する', async () => {
    // Arrange
    server.use(http.get('/api/me', () => new HttpResponse(null, { status: 401 })));

    // Act
    render(<App />);

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent('認証が必要です');
  });
});
