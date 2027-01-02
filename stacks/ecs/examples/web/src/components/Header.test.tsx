import { describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import { Header } from './Header';

describe('Header', () => {
  it('見出しに「注文・ユーザ管理」を表示する', () => {
    // Arrange
    const me = { email: 'viewer@example.com', role: 'viewer' as const, groups: [] };

    // Act
    render(<Header me={me} />);

    // Assert
    expect(screen.getByRole('heading', { name: '注文・ユーザ管理' })).toBeInTheDocument();
  });

  it('ログイン中のユーザの email、ロールのバッジ、所属グループのチップを表示する', () => {
    // Arrange
    const me = { email: 'admin@example.com', role: 'admin' as const, groups: ['dev', 'ops'] };

    // Act
    render(<Header me={me} />);

    // Assert
    expect(screen.getByText('admin@example.com')).toBeInTheDocument();
    const badge = screen.getByText('管理者');
    expect(badge).toHaveClass('role-badge', 'role-admin');
    const chips = screen.getByRole('list', { name: '所属グループ' });
    expect(within(chips).getAllByRole('listitem').map((item) => item.textContent)).toEqual([
      'dev',
      'ops',
    ]);
  });

  it('所属グループがなければ「グループなし」と表示する', () => {
    // Arrange
    const me = { email: 'viewer@example.com', role: 'viewer' as const, groups: [] };

    // Act
    render(<Header me={me} />);

    // Assert
    expect(screen.getByText('グループなし')).toBeInTheDocument();
    expect(screen.queryByRole('list', { name: '所属グループ' })).not.toBeInTheDocument();
  });

  it('ログアウトのボタンは /logout へ POST する', () => {
    // Arrange
    const me = { email: 'viewer@example.com', role: 'viewer' as const, groups: [] };

    // Act
    render(<Header me={me} />);

    // Assert
    const logout = screen.getByRole('button', { name: 'ログアウト' });
    expect(logout.closest('form')).toHaveAttribute('action', '/logout');
    expect(logout.closest('form')).toHaveAttribute('method', 'post');
  });
});
