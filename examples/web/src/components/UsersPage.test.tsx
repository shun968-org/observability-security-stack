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
    it('全ユーザの一覧を表示する', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: adminUsers })));

      // Act
      render(<UsersPage me={adminMe} />);

      // Assert
      expect(await screen.findByText('bob@example.com')).toBeInTheDocument();
      expect(screen.getByText('carol@example.com')).toBeInTheDocument();
      expect(screen.getByText('admin@example.com')).toBeInTheDocument();
    });

    it('ロールを変更できる', async () => {
      // Arrange
      const user = userEvent.setup();
      let receivedBody: unknown;
      server.use(
        http.get('/api/users', () => HttpResponse.json({ users: adminUsers })),
        http.put('/api/users/:email', async ({ request }) => {
          receivedBody = await request.json();
          return HttpResponse.json({ email: 'bob@example.com', role: 'operator', groups: ['dev', 'ops'] });
        }),
      );
      render(<UsersPage me={adminMe} />);
      await screen.findByText('bob@example.com');

      // Act
      await user.selectOptions(within(rowOf('bob@example.com')).getByRole('combobox'), 'operator');

      // Assert
      await waitFor(() => expect(receivedBody).toEqual({ role: 'operator' }));
      expect(within(rowOf('bob@example.com')).getByRole('combobox')).toHaveValue('operator');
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
      await user.click(within(rowOf('bob@example.com')).getByRole('button', { name: 'ops から除籍' }));

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/bob%40example.com/groups/ops'));
      expect(within(rowOf('bob@example.com')).queryByText('ops')).not.toBeInTheDocument();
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
      await user.click(within(rowOf('bob@example.com')).getByRole('button', { name: '削除' }));

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/bob%40example.com'));
      expect(screen.queryByText('bob@example.com')).not.toBeInTheDocument();
    });

    it('自分自身の行には変更・削除の操作を出さない', async () => {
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

      // Assert
      expect(await screen.findByRole('alert')).toHaveTextContent('権限がありません');
    });
  });

  describe('manager', () => {
    it('共有グループのユーザ一覧を表示する', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));

      // Act
      render(<UsersPage me={managerMe} />);

      // Assert
      expect(await screen.findByText('viewer@example.com')).toBeInTheDocument();
      expect(screen.getByText('operator@example.com')).toBeInTheDocument();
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

    it('viewer / operator 以外のユーザのロールは変更できない', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));

      // Act
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Assert
      expect(within(rowOf('other-manager@example.com')).queryByRole('combobox')).not.toBeInTheDocument();
      expect(within(rowOf('admin@example.com')).queryByRole('combobox')).not.toBeInTheDocument();
    });

    it('自分が所属するグループからのみ除籍できる', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Act
      const row = rowOf('viewer@example.com');

      // Assert
      expect(within(row).getByRole('button', { name: 'dev から除籍' })).toBeInTheDocument();
      expect(within(row).queryByRole('button', { name: 'ops から除籍' })).not.toBeInTheDocument();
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
        within(rowOf('viewer@example.com')).getByRole('button', { name: 'dev から除籍' }),
      );

      // Assert
      await waitFor(() => expect(calledUrl).toBe('/api/users/viewer%40example.com/groups/dev'));
      expect(screen.queryByRole('button', { name: '追加' })).not.toBeInTheDocument();
      expect(screen.queryByRole('button', { name: '削除' })).not.toBeInTheDocument();
      expect(screen.queryByLabelText('追加するグループ')).not.toBeInTheDocument();
    });

    it('自分自身の行には操作を出さない', async () => {
      // Arrange
      server.use(http.get('/api/users', () => HttpResponse.json({ users: managerUsers })));

      // Act
      render(<UsersPage me={managerMe} />);
      await screen.findByText('viewer@example.com');

      // Assert
      const selfRow = rowOf('mgr@example.com');
      expect(within(selfRow).queryByRole('combobox')).not.toBeInTheDocument();
      expect(within(selfRow).queryByRole('button')).not.toBeInTheDocument();
    });
  });
});
