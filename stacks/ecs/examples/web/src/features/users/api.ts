// ユーザ管理の API 呼び出し。
import { request, type Role } from '../../api/client';

export interface User {
  email: string;
  role: Role;
  groups: string[];
}

// ユーザ登録の応答。invite_sent は新規登録のときだけ入る(招待メールを送れたか)。
export interface UpsertUserResult extends User {
  invite_sent?: boolean;
}

export async function listUsers(): Promise<User[]> {
  const body = await request<{ users: User[] }>('/users');
  return body.users;
}

export function updateUserRole(email: string, role: Role): Promise<UpsertUserResult> {
  return request<UpsertUserResult>(`/users/${encodeURIComponent(email)}`, {
    method: 'PUT',
    body: JSON.stringify({ role }),
  });
}

export function resendInvite(email: string): Promise<{ email: string; invite_sent: boolean }> {
  return request<{ email: string; invite_sent: boolean }>(
    `/users/${encodeURIComponent(email)}/invite`,
    { method: 'POST' },
  );
}

export function addUserGroup(email: string, group: string): Promise<void> {
  return request<void>(
    `/users/${encodeURIComponent(email)}/groups/${encodeURIComponent(group)}`,
    { method: 'PUT' },
  );
}

export function removeUserGroup(email: string, group: string): Promise<void> {
  return request<void>(
    `/users/${encodeURIComponent(email)}/groups/${encodeURIComponent(group)}`,
    { method: 'DELETE' },
  );
}

export function deleteUser(email: string): Promise<void> {
  return request<void>(`/users/${encodeURIComponent(email)}`, { method: 'DELETE' });
}
