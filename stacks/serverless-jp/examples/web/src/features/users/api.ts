// ユーザ管理の API 呼び出し。
import { request, type Role } from '../../api/client';

export interface User {
  email: string;
  role: Role;
  groups: string[];
}

export async function listUsers(): Promise<User[]> {
  const body = await request<{ users: User[] }>('/users');
  return body.users;
}

export function updateUserRole(email: string, role: Role): Promise<User> {
  return request<User>(`/users/${encodeURIComponent(email)}`, {
    method: 'PUT',
    body: JSON.stringify({ role }),
  });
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
