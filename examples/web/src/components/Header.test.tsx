import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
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

  it('ログイン中のユーザの email、ロール、所属グループを表示する', () => {
    // Arrange
    const me = { email: 'admin@example.com', role: 'admin' as const, groups: ['dev', 'ops'] };

    // Act
    render(<Header me={me} />);

    // Assert
    expect(screen.getByText('admin@example.com')).toBeInTheDocument();
    expect(screen.getByText('ロール: 管理者')).toBeInTheDocument();
    expect(screen.getByText('所属グループ: dev, ops')).toBeInTheDocument();
  });

  it('所属グループがなければ「なし」と表示する', () => {
    // Arrange
    const me = { email: 'viewer@example.com', role: 'viewer' as const, groups: [] };

    // Act
    render(<Header me={me} />);

    // Assert
    expect(screen.getByText('所属グループ: なし')).toBeInTheDocument();
  });

  it('ログアウトのリンクは /logout を指す', () => {
    // Arrange
    const me = { email: 'viewer@example.com', role: 'viewer' as const, groups: [] };

    // Act
    render(<Header me={me} />);

    // Assert
    expect(screen.getByRole('link', { name: 'ログアウト' })).toHaveAttribute('href', '/logout');
  });
});
