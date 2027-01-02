import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { fakeSession } from '../../test/session';
import { LoginPage } from './LoginPage';
import { SignInError } from './session';

describe('LoginPage', () => {
  it('仮パスワードで入ると、新しいパスワードを決める画面に進む', async () => {
    // Arrange
    const user = userEvent.setup();
    const session = fakeSession();
    session.signIn.mockResolvedValue('new-password');
    const onSignedIn = vi.fn();
    render(<LoginPage session={session} onSignedIn={onSignedIn} />);

    // Act
    await user.type(screen.getByLabelText('メールアドレス'), ' viewer@example.com ');
    await user.type(screen.getByLabelText('パスワード'), 'temporary');
    await user.click(screen.getByRole('button', { name: 'ログイン' }));

    // Assert
    expect(await screen.findByRole('heading', { name: '新しいパスワードの設定' })).toHaveFocus();
    expect(session.signIn).toHaveBeenCalledWith('viewer@example.com', 'temporary');
    expect(onSignedIn).not.toHaveBeenCalled();

    // Act: 確認用が違えば送らない。
    await user.type(screen.getByLabelText('新しいパスワード'), 'next-password');
    await user.type(screen.getByLabelText('新しいパスワード(確認)'), 'other');
    await user.click(screen.getByRole('button', { name: 'パスワードを設定してログイン' }));

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('確認用のパスワードが一致しません');
    expect(session.setNewPassword).not.toHaveBeenCalled();

    // Act
    await user.clear(screen.getByLabelText('新しいパスワード(確認)'));
    await user.type(screen.getByLabelText('新しいパスワード(確認)'), 'next-password');
    await user.click(screen.getByRole('button', { name: 'パスワードを設定してログイン' }));

    // Assert
    expect(session.setNewPassword).toHaveBeenCalledWith('next-password');
    expect(onSignedIn).toHaveBeenCalledOnce();
  });

  it('新しいパスワードの設定中にセッションが切れても、ログインの入力に戻れる', async () => {
    // Arrange
    const user = userEvent.setup();
    const session = fakeSession();
    session.signIn.mockResolvedValue('new-password');
    session.setNewPassword.mockRejectedValue(new SignInError('最初からサインインし直してください'));
    render(<LoginPage session={session} onSignedIn={() => {}} />);
    await user.type(screen.getByLabelText('メールアドレス'), 'viewer@example.com');
    await user.type(screen.getByLabelText('パスワード'), 'temporary');
    await user.click(screen.getByRole('button', { name: 'ログイン' }));
    await user.type(await screen.findByLabelText('新しいパスワード'), 'next-password');
    await user.type(screen.getByLabelText('新しいパスワード(確認)'), 'next-password');
    await user.click(screen.getByRole('button', { name: 'パスワードを設定してログイン' }));
    await screen.findByRole('alert');

    // Act
    await user.click(screen.getByRole('button', { name: 'ログインに戻る' }));

    // Assert
    expect(screen.getByRole('heading', { name: 'ログイン' })).toHaveFocus();
    expect(screen.getByLabelText('メールアドレス')).toHaveValue('viewer@example.com');
    expect(screen.getByLabelText('パスワード')).toHaveValue('');
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('失敗したら理由を入力欄に結び付けて出し、やり直せる', async () => {
    // Arrange
    const user = userEvent.setup();
    const session = fakeSession();
    session.signIn.mockRejectedValueOnce(new SignInError('メールアドレスかパスワードが違います'));
    const onSignedIn = vi.fn();
    render(<LoginPage session={session} onSignedIn={onSignedIn} />);
    await user.type(screen.getByLabelText('メールアドレス'), 'viewer@example.com');
    await user.type(screen.getByLabelText('パスワード'), 'wrong');

    // Act
    await user.click(screen.getByRole('button', { name: 'ログイン' }));

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent('メールアドレスかパスワードが違います');
    expect(screen.getByLabelText('パスワード')).toHaveAccessibleDescription(
      'メールアドレスかパスワードが違います',
    );

    // Act
    await user.click(screen.getByRole('button', { name: 'ログイン' }));

    // Assert
    expect(onSignedIn).toHaveBeenCalledOnce();
  });

  it('空のままでは送らない', async () => {
    // Arrange
    const session = fakeSession();
    render(<LoginPage session={session} onSignedIn={() => {}} />);

    // Act
    await userEvent.setup().click(screen.getByRole('button', { name: 'ログイン' }));

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('メールアドレスとパスワードを入力してください');
    expect(session.signIn).not.toHaveBeenCalled();
  });

  it('送信中はボタンを押せなくする', async () => {
    // Arrange
    const user = userEvent.setup();
    const session = fakeSession();
    session.signIn.mockReturnValue(new Promise(() => {}));
    render(<LoginPage session={session} onSignedIn={() => {}} />);
    await user.type(screen.getByLabelText('メールアドレス'), 'viewer@example.com');
    await user.type(screen.getByLabelText('パスワード'), 'dummy');

    // Act
    await user.click(screen.getByRole('button', { name: 'ログイン' }));

    // Assert
    expect(screen.getByRole('button', { name: 'ログイン中...' })).toBeDisabled();
  });
});
