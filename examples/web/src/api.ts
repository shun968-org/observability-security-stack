// API クライアント。API は同じホストの /api 配下にあり、ALB が /api/* を API に振り分ける。

export type Role = 'admin' | 'manager' | 'operator' | 'viewer';

export const ROLE_LABELS: Record<Role, string> = {
  admin: '管理者',
  manager: 'マネージャー',
  operator: 'オペレーター',
  viewer: '閲覧者',
};

export const ALL_ROLES: Role[] = ['admin', 'manager', 'operator', 'viewer'];

export interface Me {
  email: string;
  role: Role;
  groups: string[];
}

export interface Order {
  id: string;
  item: string;
}

export interface User {
  email: string;
  role: Role;
  groups: string[];
}

// HTTP ステータスとメッセージを持つ API のエラー。
export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

// ステータスごとの既定のメッセージ。応答に message がないときに使う。
function defaultMessage(status: number): string {
  switch (status) {
    case 400:
      return '入力が不正です';
    case 401:
      return '認証が必要です';
    case 403:
      return '権限がありません';
    case 404:
      return '見つかりません';
    default:
      return `エラーが発生しました (HTTP ${status})`;
  }
}

// エラー応答の本文から message を取り出す。JSON の message、なければテキストを使う。
async function readErrorMessage(response: Response): Promise<string> {
  const text = await response.text();
  if (text) {
    try {
      const body = JSON.parse(text) as { message?: unknown };
      if (typeof body.message === 'string' && body.message) {
        return body.message;
      }
    } catch {
      // JSON でなければテキストをそのまま使う。
      return text.trim();
    }
  }
  return defaultMessage(response.status);
}

// /api 配下へ JSON を送受信する。エラーは ApiError として投げる。
async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers: HeadersInit = { Accept: 'application/json' };
  if (init?.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  const response = await fetch(`/api${path}`, { ...init, headers });
  if (!response.ok) {
    throw new ApiError(response.status, await readErrorMessage(response));
  }
  if (response.status === 204) {
    return undefined as T;
  }
  return (await response.json()) as T;
}

// 例外を画面に表示するメッセージに変換する。
export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    return error.message;
  }
  return '通信に失敗しました';
}

export const api = {
  me: () => request<Me>('/me'),

  listOrders: async (): Promise<Order[]> => {
    const body = await request<{ orders: Order[] }>('/orders');
    return body.orders;
  },

  createOrder: (item: string) =>
    request<Order>('/orders', { method: 'POST', body: JSON.stringify({ item }) }),

  listUsers: async (): Promise<User[]> => {
    const body = await request<{ users: User[] }>('/users');
    return body.users;
  },

  updateUserRole: (email: string, role: Role) =>
    request<User>(`/users/${encodeURIComponent(email)}`, {
      method: 'PUT',
      body: JSON.stringify({ role }),
    }),

  addUserGroup: (email: string, group: string) =>
    request<void>(
      `/users/${encodeURIComponent(email)}/groups/${encodeURIComponent(group)}`,
      { method: 'PUT' },
    ),

  removeUserGroup: (email: string, group: string) =>
    request<void>(
      `/users/${encodeURIComponent(email)}/groups/${encodeURIComponent(group)}`,
      { method: 'DELETE' },
    ),

  deleteUser: (email: string) =>
    request<void>(`/users/${encodeURIComponent(email)}`, { method: 'DELETE' }),
};
