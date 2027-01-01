// ログイン中のユーザの API 呼び出し。
import { request, type Role } from '../../api/client';

export interface Me {
  email: string;
  role: Role;
  groups: string[];
}

export function getMe(): Promise<Me> {
  return request<Me>('/me');
}
