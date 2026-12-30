import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { OrdersPage } from './OrdersPage';
import { server } from '../test/server';

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('OrdersPage', () => {
  it('viewer には一覧だけを表示し、作成フォームを出さない', async () => {
    // Arrange
    server.use(
      http.get('/api/orders', () =>
        HttpResponse.json({ orders: [{ id: 'o-1', item: 'りんご' }] }),
      ),
    );

    // Act
    render(<OrdersPage role="viewer" />);

    // Assert
    expect(await screen.findByText('りんご')).toBeInTheDocument();
    expect(screen.queryByLabelText('品目')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '作成' })).not.toBeInTheDocument();
  });

  it('operator は注文を作成できる', async () => {
    // Arrange
    const user = userEvent.setup();
    let receivedBody: unknown;
    server.use(
      http.get('/api/orders', () =>
        HttpResponse.json({ orders: [{ id: 'o-1', item: 'りんご' }] }),
      ),
      http.post('/api/orders', async ({ request }) => {
        receivedBody = await request.json();
        return HttpResponse.json({ id: 'o-2', item: 'みかん' }, { status: 201 });
      }),
    );
    render(<OrdersPage role="operator" />);
    await screen.findByText('りんご');

    // Act
    await user.type(screen.getByLabelText('品目'), 'みかん');
    await user.click(screen.getByRole('button', { name: '作成' }));

    // Assert
    await waitFor(() => expect(receivedBody).toEqual({ item: 'みかん' }));
    const rows = screen.getAllByRole('row');
    expect(within(rows[rows.length - 1]).getByText('みかん')).toBeInTheDocument();
    expect(screen.getByLabelText('品目')).toHaveValue('');
  });

  it('作成に失敗したらエラーメッセージを表示する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
      http.post('/api/orders', () =>
        HttpResponse.json({ message: 'item は空にできません' }, { status: 400 }),
      ),
    );
    render(<OrdersPage role="admin" />);
    await screen.findByText('注文はありません');

    // Act
    await user.click(screen.getByRole('button', { name: '作成' }));

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent('item は空にできません');
  });

  it('一覧の取得に失敗したらエラーメッセージを表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/orders', () => new HttpResponse(null, { status: 401 })),
    );

    // Act
    render(<OrdersPage role="viewer" />);

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent('認証が必要です');
  });
});
