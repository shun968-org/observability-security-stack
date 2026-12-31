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

// ユーザ登録の応答。invite_sent は新規登録のときだけ入る(招待メールを送れたか)。
export interface UpsertUserResult extends User {
  invite_sent?: boolean;
}

// 画面に表示するエラーの状態。status は 401 の再ログイン導線の判定に使う。
export interface ErrorState {
  status: number | null;
  message: string;
}

// 応答を待つ上限(ミリ秒)。これを超えたらタイムアウトとして扱う。
export const REQUEST_TIMEOUT_MS = 10000;

export const SESSION_EXPIRED_MESSAGE = 'セッションが切れました。再ログインしてください';
export const TIMEOUT_MESSAGE = '応答がありません。再試行してください';
export const NETWORK_ERROR_MESSAGE =
  'ネットワークに接続できません。接続を確認して再試行してください';
export const SERVER_ERROR_MESSAGE = 'サーバーでエラーが発生しました';

// HTTP ステータスとメッセージを持つ API のエラー。
export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

// 応答が時間内に返らなかったときのエラー。
export class TimeoutError extends Error {
  constructor() {
    super(TIMEOUT_MESSAGE);
    this.name = 'TimeoutError';
  }
}

// 通信そのものに失敗したときのエラー。
export class NetworkError extends Error {
  constructor() {
    super(NETWORK_ERROR_MESSAGE);
    this.name = 'NetworkError';
  }
}

// ステータスごとの既定のメッセージ。応答に message がないときに使う。
function defaultMessage(status: number): string {
  switch (status) {
    case 400:
      return '入力が不正です';
    case 401:
      return SESSION_EXPIRED_MESSAGE;
    case 403:
      return '権限がありません';
    case 404:
      return '見つかりません';
    default:
      return status >= 500 ? SERVER_ERROR_MESSAGE : `エラーが発生しました (HTTP ${status})`;
  }
}

// エラー応答の本文から message を取り出す。
// Content-Type が JSON でない本文(ALB の HTML ページなど)は表示せず汎用メッセージにする。
async function readErrorMessage(response: Response): Promise<string> {
  const contentType = response.headers.get('content-type') ?? '';
  if (!contentType.includes('application/json')) {
    return defaultMessage(response.status);
  }
  try {
    const body = (await response.json()) as { message?: unknown };
    if (typeof body.message === 'string' && body.message) {
      return body.message;
    }
  } catch {
    // JSON として読めなければ既定のメッセージにする。
  }
  return defaultMessage(response.status);
}

// /api 配下へ JSON を送受信する。エラーは ApiError / TimeoutError / NetworkError として投げる。
async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers: HeadersInit = { Accept: 'application/json' };
  if (init?.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
  let response: Response;
  try {
    response = await fetch(`/api${path}`, { ...init, headers, signal: controller.signal });
  } catch {
    if (controller.signal.aborted) {
      throw new TimeoutError();
    }
    throw new NetworkError();
  } finally {
    clearTimeout(timer);
  }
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
    if (error.status === 401) {
      return SESSION_EXPIRED_MESSAGE;
    }
    return error.message;
  }
  if (error instanceof TimeoutError) {
    return error.message;
  }
  if (error instanceof NetworkError) {
    return error.message;
  }
  return '通信に失敗しました';
}

// 例外を画面のエラー状態に変換する。
export function toErrorState(error: unknown): ErrorState {
  return {
    status: error instanceof ApiError ? error.status : null,
    message: errorMessage(error),
  };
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
    request<UpsertUserResult>(`/users/${encodeURIComponent(email)}`, {
      method: 'PUT',
      body: JSON.stringify({ role }),
    }),

  resendInvite: (email: string) =>
    request<{ email: string; invite_sent: boolean }>(
      `/users/${encodeURIComponent(email)}/invite`,
      { method: 'POST' },
    ),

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
