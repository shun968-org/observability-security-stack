// ログイン中のユーザの API 呼び出し。
import { request, type Me } from '../../api/client';

// Me 型は共通の API の型として api/client.ts に置き、ここからも使えるようにする。
export type { Me } from '../../api/client';

export function getMe(): Promise<Me> {
  return request<Me>('/me');
}
