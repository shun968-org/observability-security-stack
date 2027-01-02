import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { OrdersPage } from './OrdersPage';
import { REQUEST_TIMEOUT_MS } from '../../api/client';
import { server } from '../../test/server';

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
  vi.useRealTimers();
});
afterAll(() => server.close());

function bodyRows(): HTMLElement[] {
  const table = screen.getByRole('table');
  return within(table).getAllByRole('row').slice(1);
}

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
    expect(screen.queryByRole('button', { name: '注文を作成' })).not.toBeInTheDocument();
  });

  it('読み込み中は role=status と aria-busy で通知する', async () => {
    // Arrange
    let release: () => void = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get('/api/orders', async () => {
        await pending;
        return HttpResponse.json({ orders: [{ id: 'o-1', item: 'りんご' }] });
      }),
    );

    // Act
    const { container } = render(<OrdersPage role="viewer" />);

    // Assert
    expect(screen.getByRole('status')).toHaveTextContent('読み込み中…');
    expect(container.querySelector('section')).toHaveAttribute('aria-busy', 'true');
    release();
    expect(await screen.findByText('りんご')).toBeInTheDocument();
    expect(container.querySelector('section')).toHaveAttribute('aria-busy', 'false');
  });

  it('operator は注文を作成でき、先頭に追加して成功を通知する', async () => {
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
    await user.click(screen.getByRole('button', { name: '注文を作成' }));

    // Assert
    await waitFor(() => expect(receivedBody).toEqual({ item: 'みかん' }));
    const rows = bodyRows();
    expect(within(rows[0]).getByText('みかん')).toBeInTheDocument();
    expect(screen.getByLabelText('品目')).toHaveValue('');
    expect(screen.getByRole('status')).toHaveTextContent('注文 o-2 を作成しました');
    expect(screen.getByRole('button', { name: '注文を作成' })).toHaveClass('primary');
  });

  it('品目が空のまま送信すると API を呼ばず、入力欄の下にエラーを出す', async () => {
    // Arrange
    const user = userEvent.setup();
    let called = false;
    server.use(
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
      http.post('/api/orders', () => {
        called = true;
        return HttpResponse.json({ id: 'o-2', item: '' }, { status: 201 });
      }),
    );
    render(<OrdersPage role="admin" />);
    await screen.findByText('注文はありません');

    // Act
    await user.type(screen.getByLabelText('品目'), '   ');
    await user.click(screen.getByRole('button', { name: '注文を作成' }));

    // Assert
    expect(called).toBe(false);
    const input = screen.getByLabelText('品目');
    expect(input).toHaveAttribute('aria-invalid', 'true');
    expect(input).toHaveAccessibleDescription('品目を入力してください');
  });

  it('作成に失敗したらサーバーの文言を入力欄の下に出す', async () => {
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
    await user.type(screen.getByLabelText('品目'), 'みかん');
    await user.click(screen.getByRole('button', { name: '注文を作成' }));

    // Assert
    const input = screen.getByLabelText('品目');
    await waitFor(() =>
      expect(input).toHaveAccessibleDescription('item は空にできません'),
    );
    expect(input).toHaveAttribute('aria-invalid', 'true');
  });

  it('一覧の取得に失敗したらエラーと再試行ボタンを表示し、再試行で読み込み直せる', async () => {
    // Arrange
    const user = userEvent.setup();
    let attempts = 0;
    server.use(
      http.get('/api/orders', () => {
        attempts += 1;
        if (attempts === 1) {
          return HttpResponse.json({ message: '一時的なエラー' }, { status: 500 });
        }
        return HttpResponse.json({ orders: [{ id: 'o-1', item: 'りんご' }] });
      }),
    );

    // Act
    render(<OrdersPage role="viewer" />);
    expect(await screen.findByRole('alert')).toHaveTextContent('一時的なエラー');
    const retry = screen.getByRole('button', { name: '再試行' });
    expect(retry).toHaveClass('secondary');
    await user.click(retry);

    // Assert
    expect(await screen.findByText('りんご')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('401 のときはセッション切れの文言と再ログインのボタンを出す', async () => {
    // Arrange
    server.use(
      http.get('/api/orders', () =>
        HttpResponse.json({ message: '認証が必要です' }, { status: 401 }),
      ),
    );

    // Act
    render(<OrdersPage role="viewer" />);

    // Assert
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('セッションが切れました。再ログインしてください');
    expect(within(alert).getByRole('button', { name: '再ログイン' })).toBeInTheDocument();
  });

  it('取得がタイムアウトしたらメッセージと再試行ボタンを出す', async () => {
    // Arrange
    vi.useFakeTimers();
    server.use(
      http.get('/api/orders', async () => {
        await new Promise(() => {});
        return HttpResponse.json({ orders: [] });
      }),
    );

    // Act
    render(<OrdersPage role="viewer" />);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(REQUEST_TIMEOUT_MS);
    });
    vi.useRealTimers();

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent(
      '応答がありません。再試行してください',
    );
    expect(screen.getByRole('button', { name: '再試行' })).toBeInTheDocument();
  });

  it('一覧が空のときは「注文はありません」を出す', async () => {
    // Arrange
    server.use(http.get('/api/orders', () => HttpResponse.json({ orders: [] })));

    // Act
    render(<OrdersPage role="viewer" />);

    // Assert
    expect(await screen.findByText('注文はありません')).toBeInTheDocument();
  });

  it('ID の値に関係なく、既定では新しい順に並び、古い順に切り替えられる', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/orders', () =>
        HttpResponse.json({
          orders: [
            // API は古い順に返す。ID は UUID なので、大小は作成の順番と関係ない。
            { id: 'b613', item: 'りんご' },
            { id: 'f376', item: 'みかん' },
            { id: '0ac0', item: 'ぶどう' },
          ],
        }),
      ),
    );
    render(<OrdersPage role="viewer" />);
    await screen.findByText('りんご');

    // Act
    const initial = bodyRows().map((row) => within(row).getAllByRole('cell')[0].textContent);
    await user.selectOptions(screen.getByLabelText('並び順'), 'asc');
    const ascending = bodyRows().map((row) => within(row).getAllByRole('cell')[0].textContent);

    // Assert
    expect(initial).toEqual(['0ac0', 'f376', 'b613']);
    expect(ascending).toEqual(['b613', 'f376', '0ac0']);
  });

  it('テーブルに caption と列見出しの scope がある', async () => {
    // Arrange
    server.use(
      http.get('/api/orders', () =>
        HttpResponse.json({ orders: [{ id: 'o-1', item: 'りんご' }] }),
      ),
    );

    // Act
    render(<OrdersPage role="viewer" />);
    const table = await screen.findByRole('table', { name: '注文一覧' });

    // Assert
    const headers = within(table).getAllByRole('columnheader');
    expect(headers.map((header) => header.textContent)).toEqual(['ID', '品目']);
    for (const header of headers) {
      expect(header).toHaveAttribute('scope', 'col');
    }
  });

  it('作成中はボタンを「作成中...」にして aria-busy を付け、二重送信を防ぐ', async () => {
    // Arrange
    const user = userEvent.setup();
    let release: () => void = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
      http.post('/api/orders', async () => {
        await pending;
        return HttpResponse.json({ id: 'o-2', item: 'みかん' }, { status: 201 });
      }),
    );
    render(<OrdersPage role="operator" />);
    await screen.findByText('注文はありません');
    await user.type(screen.getByLabelText('品目'), 'みかん');

    // Act
    await user.click(screen.getByRole('button', { name: '注文を作成' }));

    // Assert
    const busy = screen.getByRole('button', { name: '作成中...' });
    expect(busy).toBeDisabled();
    expect(busy).toHaveAttribute('aria-busy', 'true');
    release();
    expect(await screen.findByRole('button', { name: '注文を作成' })).not.toBeDisabled();
  });

  it('一覧を表示したら件数と最終更新時刻を出す', async () => {
    // Arrange
    server.use(
      http.get('/api/orders', () =>
        HttpResponse.json({
          orders: [
            { id: 'o-1', item: 'りんご' },
            { id: 'o-2', item: 'みかん' },
          ],
        }),
      ),
    );

    // Act
    render(<OrdersPage role="viewer" />);

    // Assert
    expect(await screen.findByText('2 件')).toBeInTheDocument();
    expect(screen.getByText(/^最終更新 \d{2}:\d{2}$/)).toBeInTheDocument();
  });

  it('ウィンドウがフォーカスされたら一覧を再取得する', async () => {
    // Arrange
    let calls = 0;
    server.use(
      http.get('/api/orders', () => {
        calls += 1;
        return HttpResponse.json({
          orders:
            calls === 1
              ? [{ id: 'o-1', item: 'りんご' }]
              : [
                  { id: 'o-1', item: 'りんご' },
                  { id: 'o-2', item: 'みかん' },
                ],
        });
      }),
    );
    render(<OrdersPage role="viewer" />);
    await screen.findByText('りんご');

    // Act
    act(() => {
      window.dispatchEvent(new Event('focus'));
    });

    // Assert
    expect(await screen.findByText('みかん')).toBeInTheDocument();
    expect(calls).toBe(2);
    expect(screen.getByText('2 件')).toBeInTheDocument();
  });

  it('再取得に失敗しても既存の一覧は消さない', async () => {
    // Arrange
    let calls = 0;
    server.use(
      http.get('/api/orders', () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json({ orders: [{ id: 'o-1', item: 'りんご' }] });
        }
        return HttpResponse.json({ message: '更新できません' }, { status: 500 });
      }),
    );
    render(<OrdersPage role="viewer" />);
    await screen.findByText('りんご');

    // Act
    act(() => {
      window.dispatchEvent(new Event('focus'));
    });

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent('更新できません');
    expect(screen.getByText('りんご')).toBeInTheDocument();
  });

  it('品目で絞り込め、該当しないときは「該当する注文はありません」を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/orders', () =>
        HttpResponse.json({
          orders: [
            { id: 'o-1', item: 'りんご' },
            { id: 'o-2', item: 'みかん' },
          ],
        }),
      ),
    );
    render(<OrdersPage role="viewer" />);
    await screen.findByText('りんご');

    // Act
    await user.type(screen.getByLabelText('品目で絞り込み'), 'りん');
    const matched = screen.queryByText('みかん');

    // Assert
    expect(screen.getByText('りんご')).toBeInTheDocument();
    expect(matched).not.toBeInTheDocument();
    expect(screen.queryByText('該当する注文はありません')).not.toBeInTheDocument();

    // Act
    await user.clear(screen.getByLabelText('品目で絞り込み'));
    await user.type(screen.getByLabelText('品目で絞り込み'), 'バナナ');

    // Assert
    expect(screen.getByText('該当する注文はありません')).toBeInTheDocument();
  });
});
