import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { act, render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { UsersPage } from './UsersPage';
import { server } from '../../test/server';

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

const adminMe = { email: 'admin@example.com', role: 'admin' as const, groups: ['dev'] };

const adminUsers = [
  { email: 'admin@example.com', role: 'admin', groups: ['dev'] },
  { email: 'bob@example.com', role: 'viewer', groups: ['dev', 'ops'] },
  { email: 'carol@example.com', role: 'manager', groups: ['ops'] },
];

const managerMe = { email: 'mgr@example.com', role: 'manager' as const, groups: ['dev'] };

const managerUsers = [
  { email: 'mgr@example.com', role: 'manager', groups: ['dev'] },
  { email: 'viewer@example.com', role: 'viewer', groups: ['dev', 'ops'] },
  { email: 'operator@example.com', role: 'operator', groups: ['dev'] },
  { email: 'other-manager@example.com', role: 'manager', groups: ['dev'] },
  { email: 'admin@example.com', role: 'admin', groups: ['dev'] },
];

function rowOf(email: string): HTMLElement {
  const row = screen.getByText(email).closest('tr');
  if (!row) throw new Error(`行が見つかりません: ${email}`);
  return row;
}

describe('UsersPage', () => {
  it('viewer には権限がない旨を表示し、API を呼ばない', () => {
    // Arrange
    const me = { email: 'viewer@example.com', role: 'viewer' as const, groups: [] };

    // Act
    render(<UsersPage me={me} />);

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('権限がありません');
    expect(screen.queryByRole('table')).not.toBeInTheDocument();
  });

  it('operator には権限がない旨を表示する', () => {
    // Arrange
    const me = { email: 'operator@example.com', role: 'operator' as const, groups: [] };

    // Act
    render(<UsersPage me={me} />);

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('権限がありません');
  });

  describe('admin', () => {
    it('全ユーザの一覧と、自分のロールでできることを表示する', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));

      // Act
      render(<UsersPage me={adminMe} />);

      // Assert
      expect(await screen.findByText('bob@example.com')).toBeInTheDocument();
      expect(screen.getByText('carol@example.com')).toBeInTheDocument();
      expect(screen.getByText('admin@example.com')).toBeInTheDocument();
      expect(
        screen.getByText(
          'すべてのユーザーのロール変更・グループの追加と除籍・削除ができます。',
        ),
      ).toBeInTheDocument();
    });

    it('読み込み中は role=status と aria-busy で通知する', async () => {
      // Arrange
      let release: () => void = () => {};
      const pending = new Promise<void>((resolve) => {
        release = resolve;
      });
      server.use(
        http.get('/api/users', async () => {
          await pending;
          return HttpResponse.json({ users: adminUsers });
        }),
      );

      // Act
      const { container } = render(<UsersPage me={adminMe} />);

      // Assert
      expect(screen.getByRole('status')).toHaveTextContent('読み込み中…');
      expect(container.querySelector('section')).toHaveAttribute('aria-busy', 'true');
      release();
      expect(await screen.findByText('bob@example.com')).toBeInTheDocument();
      expect(container.querySelector('section')).toHaveAttribute('aria-busy', 'false');
    });

    it('一覧の取得に失敗したら共通のエラーと再試行ボタンを表示し、再試行できる', async () => {
      // Arrange
      const user = userEvent.setup();
      let attempts = 0;
      server.use(
        http.get('/api/users', () => {
          attempts += 1;
          if (attempts === 1) {
            return HttpResponse.json({ message: '一時的なエラー' }, { status: 500 });
          }
          return HttpResponse.json({ users: adminUsers });
        }),
      );

      // Act
      render(<UsersPage me={adminMe} />);
      expect(await screen.findByRole('alert')).toHaveTextContent('一時的なエラー');
      await user.click(screen.getByRole('button', { name: '再試行' }));

      // Assert
      expect(await screen.findByText('bob@example.com')).toBeInTheDocument();
      expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    });

    it('一覧の取得が 401 のときは再ログインのリンクを出す', async () => {
      // Arrange
      server.use(
        http.get('/api/users', () =>
          HttpResponse.json({ message: '認証が必要です' }, { status: 401 }),
        ),
      );

      // Act
      render(<UsersPage me={adminMe} />);

      // Assert
      const alert = await screen.findByRole('alert');
      expect(alert).toHaveTextContent('セッションが切れました。再ログインしてください');
      expect(within(alert).getByRole('link', { name: '再ログイン' })).toHaveAttribute(
        'href',
        window.location.href,
      );
    });

    it('viewer / operator へのロール変更は確認なしで即実行し、成功を通知する', async () => {
      // Arrange
      const user = userEvent.setup();
      let receivedBody: unknown;
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email', async ({ request }) => {
          receivedBody = await request.json();
          return HttpResponse.json({
            email: 'bob@example.com',
            role: 'operator',
            groups: ['dev', 'ops'],
          });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      await user.selectOptions(within(rowOf('bob@example.com')).getByRole('combobox', { name: 'bob@example.com のロールを変更' }), 'operator');

      // Assert
      await waitFor(() => expect(receivedBody).toEqual({ role: 'operator' }));
      expect(within(rowOf('bob@example.com')).getByRole('combobox', { name: 'bob@example.com のロールを変更' })).toHaveValue('operator');
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
      expect(screen.getByRole('status')).toHaveTextContent(
        'bob@example.com をオペレーターに変更しました',
      );
    });

    it('ロール変更に失敗したら共通エラーではなく、その行の中にエラーを出す', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email', () =>
          HttpResponse.json({ message: '変更できません' }, { status: 400 }),
        ),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');
      const select = within(row).getByRole('combobox', { name: 'bob@example.com のロールを変更' });

      // Act
      await user.selectOptions(select, 'operator');

      // Assert
      expect(await within(row).findByRole('alert')).toHaveTextContent('変更できません');
      expect(select).toHaveAccessibleDescription('変更できません');
      expect(screen.getAllByRole('alert')).toHaveLength(1);
    });

    it('admin へのロール変更は確認ダイアログを出し、キャンセルすると API を呼ばず元の値に戻す', async () => {
      // Arrange
      const user = userEvent.setup();
      let called = false;
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email', () => {
          called = true;
          return HttpResponse.json({
            email: 'bob@example.com',
            role: 'admin',
            groups: ['dev', 'ops'],
          });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const select = within(rowOf('bob@example.com')).getByRole('combobox', { name: 'bob@example.com のロールを変更' });

      // Act
      await user.selectOptions(select, 'admin');
      const dialog = screen.getByRole('alertdialog');
      await user.click(within(dialog).getByRole('button', { name: 'キャンセル' }));

      // Assert
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
      expect(called).toBe(false);
      expect(select).toHaveValue('viewer');
      expect(select).toHaveFocus();
    });

    it('admin へのロール変更は確認ダイアログで「変更する」を押すと実行する', async () => {
      // Arrange
      const user = userEvent.setup();
      let receivedBody: unknown;
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email', async ({ request }) => {
          receivedBody = await request.json();
          return HttpResponse.json({
            email: 'bob@example.com',
            role: 'admin',
            groups: ['dev', 'ops'],
          });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      await user.selectOptions(within(rowOf('bob@example.com')).getByRole('combobox', { name: 'bob@example.com のロールを変更' }), 'admin');
      const dialog = screen.getByRole('alertdialog');
      const confirm = within(dialog).getByRole('button', { name: '変更する' });
      expect(confirm).toHaveClass('danger');
      await user.click(confirm);

      // Assert
      await waitFor(() => expect(receivedBody).toEqual({ role: 'admin' }));
      await waitFor(() =>
        expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument(),
      );
    });

    it('ロール変更の確認ダイアログはキャンセルにフォーカスし、Tab のフォーカスを中に閉じる', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      await user.selectOptions(within(rowOf('bob@example.com')).getByRole('combobox', { name: 'bob@example.com のロールを変更' }), 'manager');
      const dialog = screen.getByRole('alertdialog');
      const cancel = within(dialog).getByRole('button', { name: 'キャンセル' });
      const confirm = within(dialog).getByRole('button', { name: '変更する' });

      // Assert
      expect(dialog).toHaveAttribute('aria-modal', 'true');
      expect(dialog).toHaveAccessibleName();
      expect(dialog).toHaveAccessibleDescription();
      expect(cancel).toHaveFocus();
      expect(cancel).toHaveClass('secondary');
      await user.tab();
      expect(confirm).toHaveFocus();
      await user.tab();
      expect(cancel).toHaveFocus();
    });

    it('行の操作ボタンと select のアクセシブル名に email とグループ名を含める', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));

      // Act
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');

      // Assert
      expect(within(row).getByRole('combobox', { name: 'bob@example.com のロールを変更' })).toBeInTheDocument();
      expect(
        within(row).getByRole('button', { name: 'bob@example.com を ops から外す' }),
      ).toBeInTheDocument();
      expect(
        within(row).getByRole('combobox', { name: 'bob@example.com に追加するグループ' }),
      ).toBeInTheDocument();
      expect(
        within(row).queryByRole('button', { name: 'bob@example.com にグループを追加' }),
      ).not.toBeInTheDocument();
      expect(within(row).getByRole('button', { name: 'bob@example.com を削除' })).toBeInTheDocument();
    });

    it('すべての行にロールバッジを表示し、編集できる行には select を並べる', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));

      // Act
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Assert
      const selfBadge = rowOf('admin@example.com').querySelector('.role-badge');
      expect(selfBadge).toHaveClass('role-badge', 'role-admin');
      expect(selfBadge).toHaveTextContent('管理者');
      expect(within(rowOf('admin@example.com')).queryByRole('combobox')).not.toBeInTheDocument();

      const bobRow = rowOf('bob@example.com');
      const bobBadge = bobRow.querySelector('.role-badge');
      expect(bobBadge).toHaveClass('role-badge', 'role-viewer');
      expect(bobBadge).toHaveTextContent('閲覧者');
      expect(
        within(bobRow).getByRole('combobox', { name: 'bob@example.com のロールを変更' }),
      ).toBeInTheDocument();

      const carolBadge = rowOf('carol@example.com').querySelector('.role-badge');
      expect(carolBadge).toHaveClass('role-badge', 'role-manager');
      expect(carolBadge).toHaveTextContent('マネージャー');
    });

    it('グループ名のチップの中に ✕ ボタンを置き、「グループから外す」ボタンは出さない', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));

      // Act
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');

      // Assert
      const label = within(row).getByText('dev', { selector: '.group-chip-label' });
      const chip = label.closest('.group-chip');
      expect(chip).toHaveClass('group-chip');
      expect(label).toHaveClass('group-chip-label', 'mono');
      const removeButton = within(row).getByRole('button', {
        name: 'bob@example.com を dev から外す',
      });
      expect(chip).toContainElement(removeButton);
      expect(removeButton).toHaveClass('group-chip-remove');
      expect(removeButton).toHaveTextContent('✕');
      expect(
        within(row).queryByRole('button', { name: /グループから外す/ }),
      ).not.toBeInTheDocument();
    });

    it('グループがない行は「グループなし」と表示する', async () => {
      // Arrange
      server.use(
        http.get('/api/users', () =>
          HttpResponse.json({
            users: [
              { email: 'admin@example.com', role: 'admin', groups: ['dev'] },
              { email: 'dave@example.com', role: 'viewer', groups: [] },
            ],
          }),
        ),
      );

      // Act
      render(<UsersPage me={adminMe} />);
      await screen.findByText('dave@example.com');

      // Assert
      const row = rowOf('dave@example.com');
      expect(within(row).getByText('グループなし')).toBeInTheDocument();
      expect(within(row).queryByRole('list')).not.toBeInTheDocument();
    });

    it('追加するグループの select に読み込み済みユーザーのグループを重複なく並べ、最後に新しいグループの選択肢を置く', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));

      // Act
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const select = within(rowOf('bob@example.com')).getByRole('combobox', {
        name: 'bob@example.com に追加するグループ',
      });
      const options = within(select).getAllByRole('option');

      // Assert: プレースホルダーは選択肢に出さない(disabled かつ hidden)。
      expect(options.map((option) => option.textContent)).toEqual([
        'dev',
        'ops',
        '新しいグループを入力…',
      ]);
      const placeholder = within(select)
        .getAllByRole('option', { hidden: true })
        .find((option) => option.getAttribute('value') === '');
      expect(placeholder).toBeDefined();
      expect(placeholder).toHaveTextContent('グループを追加…');
      expect(placeholder).toHaveValue('');
      expect(placeholder).toBeDisabled();
      expect(select).toHaveValue('');
    });

    it('既存グループを select で選んだ時点で追加し、成功後は select の値を空に戻す', async () => {
      // Arrange
      const user = userEvent.setup();
      let calledUrl = '';
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email/groups/:group', ({ request }) => {
          calledUrl = new URL(request.url).pathname;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');
      const select = within(row).getByRole('combobox', {
        name: 'bob@example.com に追加するグループ',
      });

      // Act
      await user.selectOptions(select, 'dev');

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/bob%40example.com/groups/dev'));
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
      expect(
        within(row).queryByRole('button', { name: 'bob@example.com にグループを追加' }),
      ).not.toBeInTheDocument();
      expect(select).toHaveValue('');
      expect(select).not.toBeDisabled();
      expect(screen.getByRole('status')).toHaveTextContent(
        'bob@example.com にグループ「dev」を追加しました',
      );
    });

    it('select で「新しいグループを入力…」を選ぶとテキスト入力に切り替わり、追加時に確認ダイアログを出す', async () => {
      // Arrange
      const user = userEvent.setup();
      let called = false;
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email/groups/:group', () => {
          called = true;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');

      // Act
      await user.selectOptions(
        within(row).getByRole('combobox', { name: 'bob@example.com に追加するグループ' }),
        '新しいグループを入力…',
      );
      const input = within(row).getByRole('textbox', {
        name: 'bob@example.com に追加するグループ',
      });
      expect(input).toHaveAttribute('placeholder', '新しいグループ名');
      await user.type(input, 'security');
      const addButton = within(row).getByRole('button', {
        name: 'bob@example.com にグループを追加',
      });
      await user.click(addButton);
      const dialog = screen.getByRole('alertdialog');

      // Assert
      expect(dialog.textContent).toContain(
        '新しいグループ「security」を作成します。よろしいですか？',
      );
      expect(called).toBe(false);

      // Act
      await user.click(within(dialog).getByRole('button', { name: 'キャンセル' }));

      // Assert
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
      expect(called).toBe(false);
      expect(addButton).toHaveFocus();
      expect(
        within(row).getByRole('textbox', { name: 'bob@example.com に追加するグループ' }),
      ).toHaveValue('security');
    });

    it('新しいグループの確認で「作成する」を押すと追加し、成功を通知して select に戻る', async () => {
      // Arrange
      const user = userEvent.setup();
      let calledUrl = '';
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email/groups/:group', ({ request }) => {
          calledUrl = new URL(request.url).pathname;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');

      // Act
      await user.selectOptions(
        within(row).getByRole('combobox', { name: 'bob@example.com に追加するグループ' }),
        '新しいグループを入力…',
      );
      await user.type(
        within(row).getByRole('textbox', { name: 'bob@example.com に追加するグループ' }),
        'security',
      );
      await user.click(
        within(row).getByRole('button', { name: 'bob@example.com にグループを追加' }),
      );
      const dialog = screen.getByRole('alertdialog');
      await user.click(within(dialog).getByRole('button', { name: '作成する' }));

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/bob%40example.com/groups/security'));
      const updatedRow = rowOf('bob@example.com');
      expect(
        within(updatedRow).getByText('security', { selector: '.group-chip-label' }),
      ).toBeInTheDocument();
      expect(
        within(updatedRow).getByRole('combobox', { name: 'bob@example.com に追加するグループ' }),
      ).toHaveValue('');
      expect(
        within(updatedRow).queryByRole('textbox', { name: 'bob@example.com に追加するグループ' }),
      ).not.toBeInTheDocument();
      expect(screen.getByRole('status')).toHaveTextContent(
        'bob@example.com にグループ「security」を追加しました',
      );
    });

    it('既存グループが 1 つも無いときは select の代わりにテキスト入力を出し、空のままでは送信しない', async () => {
      // Arrange
      const user = userEvent.setup();
      let called = false;
      server.use(
        http.get('/api/users', () =>
          HttpResponse.json({
            users: [
              { email: 'admin@example.com', role: 'admin', groups: [] },
              { email: 'dave@example.com', role: 'viewer', groups: [] },
            ],
          }),
        ),
        http.put('/api/users/:email/groups/:group', () => {
          called = true;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('dave@example.com');
      const row = rowOf('dave@example.com');

      // Act
      expect(
        within(row).queryByRole('combobox', { name: 'dave@example.com に追加するグループ' }),
      ).not.toBeInTheDocument();
      const input = within(row).getByRole('textbox', {
        name: 'dave@example.com に追加するグループ',
      });
      expect(input).toHaveAttribute('placeholder', '新しいグループ名');
      await user.click(
        within(row).getByRole('button', { name: 'dave@example.com にグループを追加' }),
      );

      // Assert
      expect(called).toBe(false);
      expect(within(row).getByText('グループ名を入力してください')).toBeInTheDocument();
      expect(input).toHaveAttribute('aria-invalid', 'true');
      expect(input).toHaveAccessibleDescription('グループ名を入力してください');
    });

    it('グループの追加に失敗したら行内にエラーを出し、select の値を空に戻す', async () => {
      // Arrange
      const user = userEvent.setup();
      let calls = 0;
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email/groups/:group', () => {
          calls += 1;
          return HttpResponse.json({ message: '追加できません' }, { status: 400 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');
      const select = within(row).getByRole('combobox', {
        name: 'bob@example.com に追加するグループ',
      });

      // Act
      await user.selectOptions(select, 'dev');

      // Assert
      expect(await within(row).findByText('追加できません')).toBeInTheDocument();
      expect(select).toHaveValue('');
      expect(select).not.toBeDisabled();
      expect(select).toHaveAttribute('aria-invalid', 'true');
      expect(select).toHaveAccessibleDescription('追加できません');
      expect(screen.getAllByRole('alert')).toHaveLength(1);

      // Act: 同じグループを選び直せる
      await user.selectOptions(select, 'dev');

      // Assert
      await waitFor(() => expect(calls).toBe(2));
    });

    it('新しいグループの追加に失敗したら入力した値を保持し、行内にエラーを出す', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email/groups/:group', () =>
          HttpResponse.json({ message: '追加できません' }, { status: 400 }),
        ),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');

      // Act
      await user.selectOptions(
        within(row).getByRole('combobox', { name: 'bob@example.com に追加するグループ' }),
        '新しいグループを入力…',
      );
      const input = within(row).getByRole('textbox', {
        name: 'bob@example.com に追加するグループ',
      });
      await user.type(input, 'security');
      await user.click(
        within(row).getByRole('button', { name: 'bob@example.com にグループを追加' }),
      );
      await user.click(
        within(screen.getByRole('alertdialog')).getByRole('button', { name: '作成する' }),
      );

      // Assert
      expect(await within(row).findByText('追加できません')).toBeInTheDocument();
      expect(
        within(row).getByRole('textbox', { name: 'bob@example.com に追加するグループ' }),
      ).toHaveValue('security');
      expect(input).toHaveAttribute('aria-invalid', 'true');
      expect(screen.getAllByRole('alert')).toHaveLength(1);
    });

    it('グループの追加中は select を disabled にして aria-busy を付け、二重追加を防ぐ', async () => {
      // Arrange
      const user = userEvent.setup();
      let release: () => void = () => {};
      const pending = new Promise<void>((resolve) => {
        release = resolve;
      });
      let calls = 0;
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email/groups/:group', async () => {
          calls += 1;
          await pending;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');
      const select = within(row).getByRole('combobox', {
        name: 'bob@example.com に追加するグループ',
      });

      // Act
      await user.selectOptions(select, 'dev');

      // Assert
      expect(select).toBeDisabled();
      expect(select).toHaveAttribute('aria-busy', 'true');
      expect(select).toHaveValue('');
      expect(calls).toBe(1);
      release();
      await waitFor(() => expect(select).not.toBeDisabled());
      expect(select).toHaveValue('');
      expect(select).not.toHaveAttribute('aria-busy');
    });

    it('グループ追加の select と「＋ 追加」ボタンに、対象の email を含む aria-label を付ける', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));

      // Act
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');
      const select = within(row).getByRole('combobox', {
        name: 'bob@example.com に追加するグループ',
      });
      expect(select).toHaveAttribute('aria-label', 'bob@example.com に追加するグループ');
      expect(
        within(row).queryByRole('button', { name: 'bob@example.com にグループを追加' }),
      ).not.toBeInTheDocument();
      await user.selectOptions(select, '新しいグループを入力…');
      const button = within(row).getByRole('button', {
        name: 'bob@example.com にグループを追加',
      });

      // Assert
      expect(button).toHaveAttribute('aria-label', 'bob@example.com にグループを追加');
      expect(within(row).queryByText('追加するグループ')).not.toBeInTheDocument();
    });

    it('テーブルに caption と列見出しの scope がある', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));

      // Act
      render(<UsersPage me={adminMe} />);
      const table = await screen.findByRole('table', { name: 'ユーザー一覧' });

      // Assert
      const headers = within(table).getAllByRole('columnheader');
      expect(headers.map((header) => header.textContent)).toEqual([
        'メール',
        'ロール',
        'グループ',
        '操作',
      ]);
      for (const header of headers) {
        expect(header).toHaveAttribute('scope', 'col');
      }
    });

    it('ロール変更中はその行の select を disabled にし、完了したら戻す', async () => {
      // Arrange
      const user = userEvent.setup();
      let release: () => void = () => {};
      const pending = new Promise<void>((resolve) => {
        release = resolve;
      });
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email', async () => {
          await pending;
          return HttpResponse.json({
            email: 'bob@example.com',
            role: 'operator',
            groups: ['dev', 'ops'],
          });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const select = within(rowOf('bob@example.com')).getByRole('combobox', {
        name: 'bob@example.com のロールを変更',
      });

      // Act
      await user.selectOptions(select, 'operator');

      // Assert
      expect(select).toBeDisabled();
      release();
      await waitFor(() => expect(select).not.toBeDisabled());
      expect(select).toHaveValue('operator');
    });

    it('削除の確認中は実行ボタンを「削除中...」にして aria-busy を付け、二重送信を防ぐ', async () => {
      // Arrange
      const user = userEvent.setup();
      let release: () => void = () => {};
      const pending = new Promise<void>((resolve) => {
        release = resolve;
      });
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.delete('/api/users/:email', async () => {
          await pending;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      await user.click(
        within(rowOf('bob@example.com')).getByRole('button', { name: 'bob@example.com を削除' }),
      );
      const dialog = screen.getByRole('alertdialog');

      // Act
      await user.click(within(dialog).getByRole('button', { name: '削除する' }));

      // Assert
      const busy = within(dialog).getByRole('button', { name: '削除中...' });
      expect(busy).toBeDisabled();
      expect(busy).toHaveAttribute('aria-busy', 'true');
      release();
      await waitFor(() =>
        expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument(),
      );
    });

    it('一覧を表示したら件数と最終更新時刻を出す', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));

      // Act
      render(<UsersPage me={adminMe} />);

      // Assert
      expect(await screen.findByText('3 件')).toBeInTheDocument();
      expect(screen.getByText(/^最終更新 \d{2}:\d{2}$/)).toBeInTheDocument();
    });

    it('ウィンドウがフォーカスされたら一覧を再取得する', async () => {
      // Arrange
      let calls = 0;
      server.use(
        http.get('/api/users', () => {
          calls += 1;
          return HttpResponse.json({
            users:
              calls === 1
                ? adminUsers
                : [...adminUsers, { email: 'dave@example.com', role: 'viewer', groups: [] }],
          });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      act(() => {
        window.dispatchEvent(new Event('focus'));
      });

      // Assert
      expect(await screen.findByText('dave@example.com')).toBeInTheDocument();
      expect(calls).toBe(2);
      expect(screen.getByText('4 件')).toBeInTheDocument();
    });

    it('再取得に失敗しても既存の一覧は消さない', async () => {
      // Arrange
      let calls = 0;
      server.use(
        http.get('/api/users', () => {
          calls += 1;
          if (calls === 1) {
            return HttpResponse.json({ users: adminUsers });
          }
          return HttpResponse.json({ message: '更新できません' }, { status: 500 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      act(() => {
        window.dispatchEvent(new Event('focus'));
      });

      // Assert
      expect(await screen.findByRole('alert')).toHaveTextContent('更新できません');
      expect(screen.getByText('bob@example.com')).toBeInTheDocument();
    });

    it('グループから外すことができ、成功を通知し、次の行の同じ操作へフォーカスを移す', async () => {
      // Arrange
      const user = userEvent.setup();
      let calledUrl = '';
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.delete('/api/users/:email/groups/:group', ({ request }) => {
          calledUrl = new URL(request.url).pathname;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      const removeButton = within(rowOf('bob@example.com')).getByRole('button', {
        name: 'bob@example.com を ops から外す',
      });
      expect(removeButton).toHaveClass('group-chip-remove');
      expect(removeButton).toHaveTextContent('✕');
      expect(removeButton.closest('.group-chip')).toContainElement(removeButton);
      await user.click(removeButton);
      const dialog = screen.getByRole('alertdialog');
      await user.click(within(dialog).getByRole('button', { name: '外す' }));

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/bob%40example.com/groups/ops'));
      expect(
        within(rowOf('bob@example.com')).queryByText('ops', { selector: '.group-chip-label' }),
      ).not.toBeInTheDocument();
      expect(screen.getByRole('status')).toHaveTextContent(
        'bob@example.com をグループ「ops」から外しました',
      );
      expect(
        within(rowOf('carol@example.com')).getByRole('button', {
          name: 'carol@example.com を ops から外す',
        }),
      ).toHaveFocus();
    });

    it('グループから外す操作に失敗したら、その行のボタンの下にエラーを出す', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.delete('/api/users/:email/groups/:group', () =>
          HttpResponse.json({ message: '外せません' }, { status: 400 }),
        ),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');

      // Act
      await user.click(
        within(row).getByRole('button', { name: 'bob@example.com を ops から外す' }),
      );
      await user.click(
        within(screen.getByRole('alertdialog')).getByRole('button', { name: '外す' }),
      );

      // Assert
      expect(await within(row).findByRole('alert')).toHaveTextContent('外せません');
      expect(
        within(row).getByRole('button', { name: 'bob@example.com を ops から外す' }),
      ).toHaveAccessibleDescription('外せません');
      expect(screen.getAllByRole('alert')).toHaveLength(1);
    });

    it('外す操作の確認をキャンセルすると API を呼ばず、フォーカスが元のボタンに戻る', async () => {
      // Arrange
      const user = userEvent.setup();
      let called = false;
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.delete('/api/users/:email/groups/:group', () => {
          called = true;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const removeButton = within(rowOf('bob@example.com')).getByRole('button', {
        name: 'bob@example.com を ops から外す',
      });

      // Act
      await user.click(removeButton);

      // Assert
      const dialog = screen.getByRole('alertdialog');
      expect(dialog).toHaveAccessibleDescription(/bob@example\.com/);
      expect(dialog).toHaveAccessibleDescription(/ops/);
      await user.click(within(dialog).getByRole('button', { name: 'キャンセル' }));
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
      expect(called).toBe(false);
      expect(removeButton).toHaveFocus();
    });

    it('削除の確認をキャンセルすると API を呼ばず、Escape で閉じる', async () => {
      // Arrange
      const user = userEvent.setup();
      let called = false;
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.delete('/api/users/:email', () => {
          called = true;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const deleteButton = within(rowOf('bob@example.com')).getByRole('button', {
        name: 'bob@example.com を削除',
      });

      // Act
      await user.click(deleteButton);
      expect(screen.getByRole('alertdialog')).toBeInTheDocument();
      await user.keyboard('{Escape}');

      // Assert
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
      expect(called).toBe(false);
      expect(deleteButton).toHaveFocus();
    });

    it('ユーザーを削除でき、成功を通知し、次の行の削除ボタンへフォーカスを移す', async () => {
      // Arrange
      const user = userEvent.setup();
      let calledUrl = '';
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.delete('/api/users/:email', ({ request }) => {
          calledUrl = new URL(request.url).pathname;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      const deleteButton = within(rowOf('bob@example.com')).getByRole('button', {
        name: 'bob@example.com を削除',
      });
      expect(deleteButton).toHaveClass('danger');
      await user.click(deleteButton);
      const dialog = screen.getByRole('alertdialog');
      expect(dialog).toHaveAccessibleDescription(/bob@example\.com/);
      const confirm = within(dialog).getByRole('button', { name: '削除する' });
      expect(confirm).toHaveClass('danger');
      await user.click(confirm);

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/bob%40example.com'));
      expect(screen.queryByText('bob@example.com')).not.toBeInTheDocument();
      expect(screen.getByRole('status')).toHaveTextContent('bob@example.com を削除しました');
      expect(
        within(rowOf('carol@example.com')).getByRole('button', {
          name: 'carol@example.com を削除',
        }),
      ).toHaveFocus();
    });

    it('最後の行を削除したら見出しへフォーカスを移す', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(
        http.get('/api/users', () =>
          HttpResponse.json({
            users: [
              { email: 'admin@example.com', role: 'admin', groups: ['dev'] },
              { email: 'bob@example.com', role: 'viewer', groups: [] },
            ],
          }),
        ),
        http.delete('/api/users/:email', () => new HttpResponse(null, { status: 204 })),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      await user.click(
        within(rowOf('bob@example.com')).getByRole('button', { name: 'bob@example.com を削除' }),
      );
      await user.click(
        within(screen.getByRole('alertdialog')).getByRole('button', { name: '削除する' }),
      );

      // Assert
      await waitFor(() =>
        expect(screen.queryByText('bob@example.com')).not.toBeInTheDocument(),
      );
      expect(screen.getByRole('heading', { name: 'ユーザ管理' })).toHaveFocus();
    });

    it('削除に失敗したら、その行のボタンの下にエラーを出す', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.delete('/api/users/:email', () =>
          HttpResponse.json({ message: '削除できません' }, { status: 400 }),
        ),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');

      // Act
      await user.click(
        within(row).getByRole('button', { name: 'bob@example.com を削除' }),
      );
      await user.click(
        within(screen.getByRole('alertdialog')).getByRole('button', { name: '削除する' }),
      );

      // Assert
      expect(await within(row).findByRole('alert')).toHaveTextContent('削除できません');
      expect(
        within(row).getByRole('button', { name: 'bob@example.com を削除' }),
      ).toHaveAccessibleDescription('削除できません');
      expect(screen.getAllByRole('alert')).toHaveLength(1);
    });

    it('自分自身の行には変更・削除の操作を出さず、理由を示す', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));

      // Act
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Assert
      const selfRow = rowOf('admin@example.com');
      expect(within(selfRow).queryByRole('combobox')).not.toBeInTheDocument();
      expect(within(selfRow).queryByRole('textbox')).not.toBeInTheDocument();
      expect(within(selfRow).queryByRole('button')).not.toBeInTheDocument();
      expect(within(selfRow).getByText('自分自身は変更できません')).toBeInTheDocument();
    });

    it('403 が返ったら行内にエラーメッセージを表示する', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email', () =>
          HttpResponse.json({ message: '権限がありません' }, { status: 403 }),
        ),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');

      // Act
      await user.selectOptions(within(row).getByRole('combobox', { name: 'bob@example.com のロールを変更' }), 'admin');
      await user.click(
        within(screen.getByRole('alertdialog')).getByRole('button', { name: '変更する' }),
      );

      // Assert
      expect(await within(row).findByRole('alert')).toHaveTextContent('権限がありません');
    });

    it('ユーザーが 0 件のときは表示できるユーザーがいない旨を出す', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: [] })));

      // Act
      render(<UsersPage me={adminMe} />);

      // Assert
      expect(await screen.findByText('表示できるユーザーがいません')).toBeInTheDocument();
    });

    it('メールアドレスで絞り込み、並び順を昇順・降順に切り替えられる', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      const initial = screen
        .getAllByRole('row')
        .slice(1)
        .map((row) => within(row).getAllByRole('cell')[0].textContent);
      await user.selectOptions(screen.getByLabelText('並び順'), 'desc');
      const descending = screen
        .getAllByRole('row')
        .slice(1)
        .map((row) => within(row).getAllByRole('cell')[0].textContent);
      await user.type(screen.getByLabelText('メールで絞り込み'), 'BOB');
      const filtered = screen
        .getAllByRole('row')
        .slice(1)
        .map((row) => within(row).getAllByRole('cell')[0].textContent);

      // Assert
      expect(initial).toEqual(['admin@example.com', 'bob@example.com', 'carol@example.com']);
      expect(descending).toEqual(['carol@example.com', 'bob@example.com', 'admin@example.com']);
      expect(filtered).toEqual(['bob@example.com']);
    });

    it('絞り込みに該当するユーザーがいないときは「該当するユーザーはいません」を出す', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      await user.type(screen.getByLabelText('メールで絞り込み'), 'zzz');

      // Assert
      expect(screen.getByText('該当するユーザーはいません')).toBeInTheDocument();
    });

    describe('ユーザーを登録', () => {
      it('email とロールを入力して登録すると、一覧に追加し入力をクリアして成功を伝える', async () => {
        // Arrange
        const user = userEvent.setup();
        let receivedBody: unknown;
        let calledUrl = '';
        server.use(
          http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
          http.put('/api/users/:email', async ({ request }) => {
            calledUrl = new URL(request.url).pathname;
            receivedBody = await request.json();
            return HttpResponse.json({
              email: 'new@example.com',
              role: 'operator',
              groups: [],
            });
          }),
        );
        render(<UsersPage me={adminMe} />);
        await screen.findByText('bob@example.com');

        // Act
        await user.type(screen.getByLabelText('メールアドレス'), 'new@example.com');
        await user.selectOptions(screen.getByLabelText('ロール'), 'operator');
        const submit = screen.getByRole('button', { name: 'ユーザーを登録' });
        expect(submit).toHaveClass('primary');
        await user.click(submit);

        // Assert
        await waitFor(() => expect(calledUrl).toBe('/api/users/new%40example.com'));
        expect(receivedBody).toEqual({ role: 'operator' });
        expect(await screen.findByText('new@example.com')).toBeInTheDocument();
        expect(screen.getByLabelText('メールアドレス')).toHaveValue('');
        expect(screen.getByRole('status')).toHaveTextContent('new@example.com を登録し、招待メールを送信しました');
      });

      it('招待メールを送れなかったときは、登録はできたが再送できることを伝える', async () => {
        // Arrange
        const user = userEvent.setup();
        server.use(
          http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
          http.put('/api/users/:email', () =>
            HttpResponse.json({
              email: 'new@example.com',
              role: 'viewer',
              groups: [],
              invite_sent: false,
            }),
          ),
        );
        render(<UsersPage me={adminMe} />);
        await screen.findByText('bob@example.com');

        // Act
        await user.type(screen.getByLabelText('メールアドレス'), 'new@example.com');
        await user.click(screen.getByRole('button', { name: 'ユーザーを登録' }));

        // Assert
        expect(await screen.findByRole('status')).toHaveTextContent(
          'new@example.com を登録しましたが、招待メールを送信できませんでした。一覧から再送できます。',
        );
      });

      it('admin は一覧の行から招待メールを再送できる', async () => {
        // Arrange
        const user = userEvent.setup();
        let calledUrl = '';
        let calledMethod = '';
        server.use(
          http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
          http.post('/api/users/:email/invite', ({ request }) => {
            calledUrl = new URL(request.url).pathname;
            calledMethod = request.method;
            return HttpResponse.json({ email: 'bob@example.com', invite_sent: true });
          }),
        );
        render(<UsersPage me={adminMe} />);
        await screen.findByText('bob@example.com');

        // Act
        await user.click(screen.getByRole('button', { name: 'bob@example.com に招待メールを再送' }));

        // Assert
        await waitFor(() => expect(calledUrl).toBe('/api/users/bob%40example.com/invite'));
        expect(calledMethod).toBe('POST');
        expect(await screen.findByRole('status')).toHaveTextContent(
          'bob@example.com に招待メールを再送しました',
        );
      });

      it('招待メールの再送に失敗したら行の中にエラーを出す', async () => {
        // Arrange
        const user = userEvent.setup();
        server.use(
          http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
          http.post('/api/users/:email/invite', () => new HttpResponse(null, { status: 502 })),
        );
        render(<UsersPage me={adminMe} />);
        await screen.findByText('bob@example.com');

        // Act
        await user.click(screen.getByRole('button', { name: 'bob@example.com に招待メールを再送' }));

        // Assert
        expect(await screen.findByText('サーバーでエラーが発生しました')).toBeInTheDocument();
      });

      it('email が空のまま登録すると送信せず、入力欄の下にエラーを出す', async () => {
        // Arrange
        const user = userEvent.setup();
        let called = false;
        server.use(
          http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
          http.put('/api/users/:email', () => {
            called = true;
            return HttpResponse.json({ email: '', role: 'viewer', groups: [] });
          }),
        );
        render(<UsersPage me={adminMe} />);
        await screen.findByText('bob@example.com');

        // Act
        await user.click(screen.getByRole('button', { name: 'ユーザーを登録' }));

        // Assert
        expect(called).toBe(false);
        const input = screen.getByLabelText('メールアドレス');
        expect(input).toHaveAttribute('aria-invalid', 'true');
        expect(input).toHaveAccessibleDescription('メールアドレスを入力してください');
      });

      it('email の形式が不正なら送信せず、入力欄の下にエラーを出す', async () => {
        // Arrange
        const user = userEvent.setup();
        let called = false;
        server.use(
          http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
          http.put('/api/users/:email', () => {
            called = true;
            return HttpResponse.json({ email: '', role: 'viewer', groups: [] });
          }),
        );
        render(<UsersPage me={adminMe} />);
        await screen.findByText('bob@example.com');

        // Act
        await user.type(screen.getByLabelText('メールアドレス'), 'not-an-email');
        await user.click(screen.getByRole('button', { name: 'ユーザーを登録' }));

        // Assert
        expect(called).toBe(false);
        const input = screen.getByLabelText('メールアドレス');
        expect(input).toHaveAttribute('aria-invalid', 'true');
        expect(input).toHaveAccessibleDescription('メールアドレスの形式が正しくありません');
      });

      it('登録に失敗したら入力を保持し、入力欄の下にエラーを出す', async () => {
        // Arrange
        const user = userEvent.setup();
        server.use(
          http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
          http.put('/api/users/:email', () =>
            HttpResponse.json({ message: '登録できません' }, { status: 400 }),
          ),
        );
        render(<UsersPage me={adminMe} />);
        await screen.findByText('bob@example.com');

        // Act
        await user.type(screen.getByLabelText('メールアドレス'), 'new@example.com');
        await user.click(screen.getByRole('button', { name: 'ユーザーを登録' }));

        // Assert
        expect(await screen.findByText('登録できません')).toBeInTheDocument();
        const input = screen.getByLabelText('メールアドレス');
        expect(input).toHaveValue('new@example.com');
        expect(input).toHaveAccessibleDescription('登録できません');
        expect(screen.getAllByRole('alert')).toHaveLength(1);
      });

      it('登録中はボタンを「登録中...」にして aria-busy を付け、二重送信を防ぐ', async () => {
        // Arrange
        const user = userEvent.setup();
        let release: () => void = () => {};
        const pending = new Promise<void>((resolve) => {
          release = resolve;
        });
        server.use(
          http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
          http.put('/api/users/:email', async () => {
            await pending;
            return HttpResponse.json({ email: 'new@example.com', role: 'viewer', groups: [] });
          }),
        );
        render(<UsersPage me={adminMe} />);
        await screen.findByText('bob@example.com');
        await user.type(screen.getByLabelText('メールアドレス'), 'new@example.com');

        // Act
        await user.click(screen.getByRole('button', { name: 'ユーザーを登録' }));

        // Assert
        const busy = screen.getByRole('button', { name: '登録中...' });
        expect(busy).toBeDisabled();
        expect(busy).toHaveAttribute('aria-busy', 'true');
        release();
        expect(await screen.findByRole('button', { name: 'ユーザーを登録' })).not.toBeDisabled();
      });
    });
  });

  describe('manager', () => {
    it('共有グループのユーザ一覧と、自分のロールでできることを表示する', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));

      // Act
      render(<UsersPage me={managerMe} />);

      // Assert
      expect(await screen.findByText('viewer@example.com')).toBeInTheDocument();
      expect(screen.getByText('operator@example.com')).toBeInTheDocument();
      expect(
        screen.getByText(
          '共有グループに所属する閲覧者・オペレーターのロール変更と、共有グループからの除籍ができます。',
        ),
      ).toBeInTheDocument();
    });

    it('ユーザーが 0 件のときは共有グループにユーザーがいない旨も出す', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: [] })));

      // Act
      render(<UsersPage me={managerMe} />);

      // Assert
      expect(await screen.findByText('表示できるユーザーがいません')).toBeInTheDocument();
      expect(screen.getByText('共有グループに所属するユーザーはいません')).toBeInTheDocument();
    });

    it('ユーザーを登録するフォームを出さない', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));

      // Act
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Assert
      expect(screen.queryByLabelText('メールアドレス')).not.toBeInTheDocument();
      expect(screen.queryByRole('button', { name: 'ユーザーを登録' })).not.toBeInTheDocument();
    });

    it('viewer と operator のロールだけを viewer / operator から選べる', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Act
      const select = within(rowOf('viewer@example.com')).getByRole('combobox', { name: 'viewer@example.com のロールを変更' });
      const options = within(select)
        .getAllByRole('option')
        .map((option) => (option as HTMLOptionElement).value);

      // Assert
      expect(options).toEqual(['viewer', 'operator']);
    });

    it('viewer / operator 以外のユーザのロールは変更できず、理由を表示する', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));

      // Act
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Assert
      const otherManagerRow = rowOf('other-manager@example.com');
      const adminRow = rowOf('admin@example.com');
      expect(within(otherManagerRow).queryByRole('combobox')).not.toBeInTheDocument();
      expect(within(adminRow).queryByRole('combobox')).not.toBeInTheDocument();
      expect(
        within(otherManagerRow).getByText('このロールのユーザーは変更できません'),
      ).toBeInTheDocument();
      expect(
        within(adminRow).getByText('このロールのユーザーは変更できません'),
      ).toBeInTheDocument();
      const otherManagerBadge = otherManagerRow.querySelector('.role-badge');
      expect(otherManagerBadge).toHaveClass('role-badge', 'role-manager');
      expect(otherManagerBadge).toHaveTextContent('マネージャー');
      const adminBadge = adminRow.querySelector('.role-badge');
      expect(adminBadge).toHaveClass('role-badge', 'role-admin');
      expect(adminBadge).toHaveTextContent('管理者');
    });

    it('自分が所属するグループからのみ外せる', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Act
      const row = rowOf('viewer@example.com');

      // Assert
      expect(
        within(row).getByRole('button', { name: 'viewer@example.com を dev から外す' }),
      ).toBeInTheDocument();
      expect(
        within(row).queryByRole('button', { name: 'viewer@example.com を ops から外す' }),
      ).not.toBeInTheDocument();
    });

    it('viewer を外すことができ、グループの追加とユーザーの削除はできない', async () => {
      // Arrange
      const user = userEvent.setup();
      let calledUrl = '';
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: managerUsers })),
        http.delete('/api/users/:email/groups/:group', ({ request }) => {
          calledUrl = new URL(request.url).pathname;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Act
      await user.click(
        within(rowOf('viewer@example.com')).getByRole('button', {
          name: 'viewer@example.com を dev から外す',
        }),
      );
      await user.click(
        within(screen.getByRole('alertdialog')).getByRole('button', { name: '外す' }),
      );

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/viewer%40example.com/groups/dev'));
      expect(screen.queryByRole('button', { name: /にグループを追加$/ })).not.toBeInTheDocument();
      expect(screen.queryByRole('button', { name: /を削除$/ })).not.toBeInTheDocument();
      expect(screen.queryByLabelText(/追加するグループ/)).not.toBeInTheDocument();
    });

    it('自分自身の行には操作を出さず、理由を示す', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));

      // Act
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Assert
      const selfRow = rowOf('mgr@example.com');
      expect(within(selfRow).queryByRole('combobox')).not.toBeInTheDocument();
      expect(within(selfRow).queryByRole('button')).not.toBeInTheDocument();
      expect(within(selfRow).getByText('自分自身は変更できません')).toBeInTheDocument();
    });
  });
});
