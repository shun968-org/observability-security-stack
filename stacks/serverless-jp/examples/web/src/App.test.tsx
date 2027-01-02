import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { App } from './App';
import { fakeSession } from './test/session';
import { server } from './test/server';

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
beforeEach(() => window.history.replaceState(null, '', '/'));
afterEach(() => {
  server.resetHandlers();
  window.history.replaceState(null, '', '/');
});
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
    render(<App session={fakeSession()} />);

    // Act
    expect(await screen.findByText('admin@example.com')).toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: 'ユーザ管理' }));

    // Assert
    expect(await screen.findByText('bob@example.com')).toBeInTheDocument();
    expect(within(screen.getByRole('banner')).getByText('管理者')).toHaveClass(
      'role-badge',
      'role-admin',
    );
    expect(screen.getByRole('tab', { name: 'ユーザ管理' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
    expect(screen.getByRole('tab', { name: '注文' })).toHaveAttribute('aria-selected', 'false');
  });

  it('タブは tablist / tab / tabpanel の構造を持ち、nav に aria-label がある', async () => {
    // Arrange
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: [] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
    );

    // Act
    render(<App session={fakeSession()} />);
    await screen.findByText('admin@example.com');

    // Assert
    expect(screen.getByRole('navigation', { name: '画面の切り替え' })).toBeInTheDocument();
    expect(screen.getByRole('tablist')).toBeInTheDocument();
    const panel = screen.getByRole('tabpanel', { name: '注文' });
    expect(within(panel).getByRole('heading', { name: '注文' })).toBeInTheDocument();
  });

  it('最初のフォーカス可能要素は本文へスキップで、main を指す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: [] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
    );
    render(<App session={fakeSession()} />);
    await screen.findByText('admin@example.com');

    // Act
    await user.tab();

    // Assert
    const skip = screen.getByRole('link', { name: '本文へスキップ' });
    expect(skip).toHaveFocus();
    expect(skip).toHaveAttribute('href', '#main');
    expect(screen.getByRole('main')).toHaveAttribute('id', 'main');
  });

  it('タブを切り替えるとパネルの見出しへフォーカスを移し、URL のハッシュを更新する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: [] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
      http.get('/api/users', () => HttpResponse.json({ users: [] })),
    );
    render(<App session={fakeSession()} />);
    await screen.findByText('admin@example.com');

    // Act
    await user.click(screen.getByRole('tab', { name: 'ユーザ管理' }));

    // Assert
    expect(await screen.findByRole('heading', { name: 'ユーザ管理' })).toHaveFocus();
    expect(window.location.hash).toBe('#users');
  });

  it('URL のハッシュが #users ならユーザ管理タブから始まる', async () => {
    // Arrange
    window.history.replaceState(null, '', '/#users');
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: [] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
      http.get('/api/users', () => HttpResponse.json({ users: [] })),
    );

    // Act
    render(<App session={fakeSession()} />);
    await screen.findByText('admin@example.com');

    // Assert
    expect(await screen.findByRole('tabpanel', { name: 'ユーザ管理' })).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: 'ユーザ管理' })).toHaveAttribute(
      'aria-selected',
      'true',
    );
  });

  it('ハッシュの変化に合わせてタブを切り替える', async () => {
    // Arrange
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: [] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
      http.get('/api/users', () => HttpResponse.json({ users: [] })),
    );
    render(<App session={fakeSession()} />);
    await screen.findByText('admin@example.com');
    const user = userEvent.setup();
    await user.click(screen.getByRole('tab', { name: 'ユーザ管理' }));
    await screen.findByRole('tabpanel', { name: 'ユーザ管理' });

    // Act
    act(() => {
      window.history.replaceState(null, '', '/#orders');
      window.dispatchEvent(new HashChangeEvent('hashchange'));
    });

    // Assert
    expect(await screen.findByRole('tabpanel', { name: '注文' })).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: '注文' })).toHaveAttribute('aria-selected', 'true');
  });

  it('左右の矢印キーでタブを移動できる', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: [] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
      http.get('/api/users', () => HttpResponse.json({ users: [] })),
    );
    render(<App session={fakeSession()} />);
    await screen.findByText('admin@example.com');
    const ordersTab = screen.getByRole('tab', { name: '注文' });
    const usersTab = screen.getByRole('tab', { name: 'ユーザ管理' });
    ordersTab.focus();

    // Act
    await user.keyboard('{ArrowRight}');

    // Assert
    expect(usersTab).toHaveAttribute('aria-selected', 'true');
    expect(usersTab).toHaveFocus();
    expect(window.location.hash).toBe('#users');

    // Act
    await user.keyboard('{ArrowLeft}');

    // Assert
    expect(ordersTab).toHaveAttribute('aria-selected', 'true');
    expect(ordersTab).toHaveFocus();
  });

  it('manager にはユーザ管理タブを表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'mgr@example.com', role: 'manager', groups: ['dev'] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
    );

    // Act
    render(<App session={fakeSession()} />);
    await screen.findByText('mgr@example.com');

    // Assert
    expect(screen.getByRole('tab', { name: 'ユーザ管理' })).toBeInTheDocument();
  });

  it('viewer にはユーザ管理タブを表示せず、#users でも注文タブを開く', async () => {
    // Arrange
    window.history.replaceState(null, '', '/#users');
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'viewer@example.com', role: 'viewer', groups: [] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
    );

    // Act
    render(<App session={fakeSession()} />);
    await screen.findByText('viewer@example.com');

    // Assert
    expect(screen.getByRole('tab', { name: '注文' })).toHaveAttribute('aria-selected', 'true');
    expect(screen.queryByRole('tab', { name: 'ユーザ管理' })).not.toBeInTheDocument();
  });

  it('operator にはユーザ管理タブを表示しない', async () => {
    // Arrange
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'operator@example.com', role: 'operator', groups: [] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
    );

    // Act
    render(<App session={fakeSession()} />);
    await screen.findByText('operator@example.com');

    // Assert
    expect(screen.queryByRole('tab', { name: 'ユーザ管理' })).not.toBeInTheDocument();
  });

  it('/api/me の読み込み中は role=status と aria-busy で通知する', async () => {
    // Arrange
    let release: () => void = () => {};
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.get('/api/me', async () => {
        await pending;
        return HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: [] });
      }),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
    );

    // Act
    render(<App session={fakeSession()} />);

    // Assert
    expect(screen.getByRole('status')).toHaveTextContent('読み込み中…');
    expect(screen.getByRole('main')).toHaveAttribute('aria-busy', 'true');
    release();
    expect(await screen.findByText('admin@example.com')).toBeInTheDocument();
  });

  it('/api/me の取得に失敗したら見出しとエラー、再試行ボタンを出し、再試行できる', async () => {
    // Arrange
    const user = userEvent.setup();
    let attempts = 0;
    server.use(
      http.get('/api/me', () => {
        attempts += 1;
        if (attempts === 1) {
          return HttpResponse.json({ message: '一時的なエラー' }, { status: 500 });
        }
        return HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: [] });
      }),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
    );

    // Act
    render(<App session={fakeSession()} />);

    // Assert
    expect(await screen.findByRole('heading', { name: '読み込みに失敗しました' })).toBeInTheDocument();
    expect(screen.getByRole('alert')).toHaveTextContent('一時的なエラー');
    const retry = screen.getByRole('button', { name: '再試行' });
    expect(retry).toHaveClass('secondary');
    await user.click(retry);

    // Assert
    expect(await screen.findByText('admin@example.com')).toBeInTheDocument();
  });

  it('/api/me が 401 のときはセッション切れを伝え、再ログインでログイン画面に戻る', async () => {
    // Arrange
    const session = fakeSession();
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ message: '認証が必要です' }, { status: 401 }),
      ),
    );

    // Act
    render(<App session={session} />);

    // Assert
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('セッションが切れました。再ログインしてください');
    expect(screen.getByRole('link', { name: '本文へスキップ' })).toHaveAttribute('href', '#main');

    // Act
    await userEvent.setup().click(within(alert).getByRole('button', { name: '再ログイン' }));

    // Assert
    expect(screen.getByRole('heading', { name: 'ログイン' })).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('セッションが切れました');
    expect(session.signOut).toHaveBeenCalledOnce();
  });

  it('ウィンドウに戻ったときに /api/me を取り直し、ロールが下がったらタブを追従させる', async () => {
    // Arrange
    let role: 'admin' | 'viewer' = 'admin';
    let calls = 0;
    server.use(
      http.get('/api/me', () => {
        calls += 1;
        return HttpResponse.json({ email: 'admin@example.com', role, groups: [] });
      }),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
      http.get('/api/users', () => HttpResponse.json({ users: [] })),
    );
    render(<App session={fakeSession()} />);
    expect(await screen.findByRole('tab', { name: 'ユーザ管理' })).toBeInTheDocument();

    // Act: ロールが viewer に下がったあとで、ウィンドウに戻る。
    role = 'viewer';
    await act(async () => {
      window.dispatchEvent(new Event('focus'));
    });

    // Assert
    await waitFor(() => expect(calls).toBe(2));
    await waitFor(() =>
      expect(screen.queryByRole('tab', { name: 'ユーザ管理' })).not.toBeInTheDocument(),
    );
    expect(within(screen.getByRole('banner')).getByText('閲覧者')).toBeInTheDocument();
  });

  it('ウィンドウに戻ったときに削除されていたら、未登録の案内に切り替える', async () => {
    // Arrange
    let deleted = false;
    server.use(
      http.get('/api/me', () =>
        deleted
          ? HttpResponse.json(
              { code: 'USER_NOT_REGISTERED', message: 'このアカウントは登録されていません' },
              { status: 403 },
            )
          : HttpResponse.json({ email: 'admin@example.com', role: 'admin', groups: [] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
    );
    render(<App session={fakeSession()} />);
    expect(await screen.findByText('admin@example.com')).toBeInTheDocument();

    // Act
    deleted = true;
    await act(async () => {
      window.dispatchEvent(new Event('focus'));
    });

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'このアカウントはまだ登録されていません。管理者に登録を依頼してください',
    );
    expect(screen.queryByRole('tab', { name: '注文' })).not.toBeInTheDocument();
  });

  it('/api/me が未登録の 403 を返したときは、未登録である旨を表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json(
              { code: 'USER_NOT_REGISTERED', message: 'このアカウントは登録されていません' },
              { status: 403 },
            ),
      ),
    );

    // Act
    render(<App session={fakeSession()} />);

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'このアカウントはまだ登録されていません。管理者に登録を依頼してください',
    );
  });

  it.each([
    {
      name: 'WAF がブロックした 403',
      body: { code: 'WAF_BLOCKED', message: 'Blocked by AWS WAF' },
      expected:
        'セキュリティの設定により、アクセスがブロックされました。時間をおいて再試行し、続く場合は管理者に連絡してください',
    },
    {
      name: 'コードのない 403',
      body: { message: '権限がありません' },
      expected: '権限がありません',
    },
  ])('/api/me が$nameのときは、未登録と表示しない', async ({ body, expected }) => {
    // Arrange
    server.use(http.get('/api/me', () => HttpResponse.json(body, { status: 403 })));

    // Act
    render(<App session={fakeSession()} />);

    // Assert
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent(expected);
    expect(alert).not.toHaveTextContent('登録されていません');
    expect(screen.getByRole('button', { name: '再試行' })).toBeInTheDocument();
  });

  it('サインインしていなければログイン画面を出し、API を呼ばない', async () => {
    // Arrange: ハンドラーを置かないので、API を呼ぶとテストが失敗する。
    const session = fakeSession({ idToken: () => Promise.resolve(null) });

    // Act
    render(<App session={session} />);

    // Assert
    expect(await screen.findByRole('heading', { name: 'ログイン' })).toBeInTheDocument();
    expect(screen.queryByRole('tab')).not.toBeInTheDocument();
  });

  it('ログインすると業務の画面に進み、ログアウトするとログイン画面に戻る', async () => {
    // Arrange
    const user = userEvent.setup();
    const session = fakeSession({ idToken: () => Promise.resolve(null) });
    server.use(
      http.get('/api/me', () =>
        HttpResponse.json({ email: 'viewer@example.com', role: 'viewer', groups: [] }),
      ),
      http.get('/api/orders', () => HttpResponse.json({ orders: [] })),
    );
    render(<App session={session} />);

    // Act
    await user.type(await screen.findByLabelText('メールアドレス'), 'viewer@example.com');
    await user.type(screen.getByLabelText('パスワード'), 'dummy-password');
    await user.click(screen.getByRole('button', { name: 'ログイン' }));

    // Assert
    expect(await screen.findByText('viewer@example.com')).toBeInTheDocument();
    expect(session.signIn).toHaveBeenCalledWith('viewer@example.com', 'dummy-password');

    // Act
    await user.click(screen.getByRole('button', { name: 'ログアウト' }));

    // Assert
    expect(screen.getByRole('status')).toHaveTextContent('ログアウトしました');
    expect(screen.queryByText('viewer@example.com')).not.toBeInTheDocument();
    expect(session.signOut).toHaveBeenCalledOnce();
  });
});
