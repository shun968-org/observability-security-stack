import { createContext } from 'react';

// 401 のときに「再ログイン」で呼ぶ処理。App がセッションを片付けてログイン画面に戻す処理を渡す。
export const ReloginContext = createContext<() => void>(() => window.location.reload());
