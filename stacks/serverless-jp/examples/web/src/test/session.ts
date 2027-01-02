import { vi } from 'vitest';

// 画面のテスト用のセッション。既定ではサインイン済みで、どの操作も成功する。
// 形は features/auth/session.ts の Session と同じ(使う側の型検査で確かめる)。
export function fakeSession(overrides: { idToken?: () => Promise<string | null> } = {}) {
  return {
    idToken: vi.fn(overrides.idToken ?? (() => Promise.resolve<string | null>('test-token'))),
    signIn: vi.fn((_email: string, _password: string) =>
      Promise.resolve<'done' | 'new-password'>('done'),
    ),
    setNewPassword: vi.fn((_password: string) =>
      Promise.resolve<'done' | 'new-password'>('done'),
    ),
    signOut: vi.fn(() => Promise.resolve()),
  };
}
