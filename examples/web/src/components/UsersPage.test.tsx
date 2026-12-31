import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { UsersPage } from './UsersPage';
import { server } from '../test/server';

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

    it('viewer / operator へのロール変更は確認なしで即実行する', async () => {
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
      await user.selectOptions(within(rowOf('bob@example.com')).getByRole('combobox'), 'operator');

      // Assert
      await waitFor(() => expect(receivedBody).toEqual({ role: 'operator' }));
      expect(within(rowOf('bob@example.com')).getByRole('combobox')).toHaveValue('operator');
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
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
      const select = within(rowOf('bob@example.com')).getByRole('combobox');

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
      await user.selectOptions(within(rowOf('bob@example.com')).getByRole('combobox'), 'admin');
      const dialog = screen.getByRole('alertdialog');
      await user.click(within(dialog).getByRole('button', { name: '変更する' }));

      // Assert
      await waitFor(() => expect(receivedBody).toEqual({ role: 'admin' }));
      expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    });

    it('ロール変更の確認ダイアログはキャンセルにフォーカスし、Tab のフォーカスを中に閉じる', async () => {
      // Arrange
      const user = userEvent.setup();
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      await user.selectOptions(within(rowOf('bob@example.com')).getByRole('combobox'), 'manager');
      const dialog = screen.getByRole('alertdialog');
      const cancel = within(dialog).getByRole('button', { name: 'キャンセル' });
      const confirm = within(dialog).getByRole('button', { name: '変更する' });

      // Assert
      expect(dialog).toHaveAttribute('aria-modal', 'true');
      expect(dialog).toHaveAccessibleName();
      expect(dialog).toHaveAccessibleDescription();
      expect(cancel).toHaveFocus();
      await user.tab();
      expect(confirm).toHaveFocus();
      await user.tab();
      expect(cancel).toHaveFocus();
    });

    it('グループを追加できる', async () => {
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

      // Act
      const row = rowOf('bob@example.com');
      await user.type(within(row).getByLabelText('追加するグループ'), 'security');
      await user.click(within(row).getByRole('button', { name: '追加' }));

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/bob%40example.com/groups/security'));
      expect(within(rowOf('bob@example.com')).getByText('security')).toBeInTheDocument();
      expect(within(rowOf('bob@example.com')).getByLabelText('追加するグループ')).toHaveValue('');
    });

    it('グループ名が空のまま追加すると API を呼ばず、行内にエラーを出す', async () => {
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

      // Act
      await user.click(within(rowOf('bob@example.com')).getByRole('button', { name: '追加' }));

      // Assert
      expect(called).toBe(false);
      const row = rowOf('bob@example.com');
      const input = within(row).getByLabelText('追加するグループ');
      expect(within(row).getByText('グループ名を入力してください')).toBeInTheDocument();
      expect(input).toHaveAttribute('aria-invalid', 'true');
      expect(input).toHaveAccessibleDescription('グループ名を入力してください');
    });

    it('グループの追加に失敗したら入力した値を保持し、行内にエラーを出す', async () => {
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
      await user.type(within(row).getByLabelText('追加するグループ'), 'security');
      await user.click(within(row).getByRole('button', { name: '追加' }));

      // Assert
      expect(await within(row).findByText('追加できません')).toBeInTheDocument();
      expect(within(row).getByLabelText('追加するグループ')).toHaveValue('security');
      expect(within(row).getByLabelText('追加するグループ')).toHaveAttribute('aria-invalid', 'true');
      expect(screen.queryByText('追加できません', { selector: 'section > p' })).not.toBeInTheDocument();
    });

    it('グループの追加中は追加ボタンを disabled にして二重送信を防ぐ', async () => {
      // Arrange
      const user = userEvent.setup();
      let release: () => void = () => {};
      const pending = new Promise<void>((resolve) => {
        release = resolve;
      });
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email/groups/:group', async () => {
          await pending;
          return new HttpResponse(null, { status: 204 });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');
      const row = rowOf('bob@example.com');

      // Act
      await user.type(within(row).getByLabelText('追加するグループ'), 'security');
      const button = within(row).getByRole('button', { name: '追加' });
      await user.click(button);

      // Assert
      expect(button).toBeDisabled();
      release();
      await waitFor(() => expect(button).not.toBeDisabled());
    });

    it('グループから除籍できる', async () => {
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
      await user.click(
        within(rowOf('bob@example.com')).getByRole('button', {
          name: 'bob@example.com を ops から除籍',
        }),
      );
      const dialog = screen.getByRole('alertdialog');
      await user.click(within(dialog).getByRole('button', { name: '除籍する' }));

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/bob%40example.com/groups/ops'));
      expect(within(rowOf('bob@example.com')).queryByText('ops')).not.toBeInTheDocument();
    });

    it('除籍の確認をキャンセルすると API を呼ばず、フォーカスが元のボタンに戻る', async () => {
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
        name: 'bob@example.com を ops から除籍',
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

    it('ユーザを削除できる', async () => {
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
      await user.click(
        within(rowOf('bob@example.com')).getByRole('button', { name: 'bob@example.com を削除' }),
      );
      const dialog = screen.getByRole('alertdialog');
      expect(dialog).toHaveAccessibleDescription(/bob@example\.com/);
      const confirm = within(dialog).getByRole('button', { name: '削除する' });
      expect(confirm).toHaveClass('danger');
      await user.click(confirm);

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/bob%40example.com'));
      expect(screen.queryByText('bob@example.com')).not.toBeInTheDocument();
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

    it('403 が返ったらエラーメッセージを表示する', async () => {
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

      // Act
      await user.selectOptions(within(rowOf('bob@example.com')).getByRole('combobox'), 'admin');
      await user.click(
        within(screen.getByRole('alertdialog')).getByRole('button', { name: '変更する' }),
      );

      // Assert
      expect(await screen.findByRole('alert')).toHaveTextContent('権限がありません');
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
        await user.click(screen.getByRole('button', { name: '登録' }));

        // Assert
        await waitFor(() =>
          expect(calledUrl).toBe('/api/users/new%40example.com'),
        );
        expect(receivedBody).toEqual({ role: 'operator' });
        expect(await screen.findByText('new@example.com')).toBeInTheDocument();
        expect(screen.getByLabelText('メールアドレス')).toHaveValue('');
        expect(screen.getByRole('status')).toHaveTextContent('new@example.com を登録しました');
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
        await user.click(screen.getByRole('button', { name: '登録' }));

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
        await user.click(screen.getByRole('button', { name: '登録' }));

        // Assert
        expect(called).toBe(false);
        const input = screen.getByLabelText('メールアドレス');
        expect(input).toHaveAttribute('aria-invalid', 'true');
        expect(input).toHaveAccessibleDescription('メールアドレスの形式が正しくありません');
      });

      it('登録に失敗したら入力を保持し、エラーを出す', async () => {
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
        await user.click(screen.getByRole('button', { name: '登録' }));

        // Assert
        expect(await screen.findByText('登録できません')).toBeInTheDocument();
        expect(screen.getByLabelText('メールアドレス')).toHaveValue('new@example.com');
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

    it('ユーザーを登録するフォームを出さない', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));

      // Act
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Assert
      expect(screen.queryByLabelText('メールアドレス')).not.toBeInTheDocument();
      expect(screen.queryByRole('button', { name: '登録' })).not.toBeInTheDocument();
    });

    it('viewer と operator のロールだけを viewer / operator から選べる', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Act
      const select = within(rowOf('viewer@example.com')).getByRole('combobox');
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
    });

    it('自分が所属するグループからのみ除籍できる', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Act
      const row = rowOf('viewer@example.com');

      // Assert
      expect(
        within(row).getByRole('button', { name: 'viewer@example.com を dev から除籍' }),
      ).toBeInTheDocument();
      expect(
        within(row).queryByRole('button', { name: 'viewer@example.com を ops から除籍' }),
      ).not.toBeInTheDocument();
    });

    it('viewer を除籍でき、グループの追加とユーザの削除はできない', async () => {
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
          name: 'viewer@example.com を dev から除籍',
        }),
      );
      await user.click(
        within(screen.getByRole('alertdialog')).getByRole('button', { name: '除籍する' }),
      );

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/viewer%40example.com/groups/dev'));
      expect(screen.queryByRole('button', { name: '追加' })).not.toBeInTheDocument();
      expect(screen.queryByRole('button', { name: /を削除$/ })).not.toBeInTheDocument();
      expect(screen.queryByLabelText('追加するグループ')).not.toBeInTheDocument();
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
