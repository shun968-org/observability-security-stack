import { useEffect, useState } from 'react';
import { ApiError, api, errorMessage, type Me } from './api';
import { Header } from './components/Header';
import { OrdersPage } from './components/OrdersPage';
import { UsersPage } from './components/UsersPage';

type Tab = 'orders' | 'users';

// アプリ全体。ログイン中のユーザを /api/me から取得し、タブで注文とユーザ管理を切り替える。
export function App() {
  const [me, setMe] = useState<Me | null>(null);
  const [error, setError] = useState<{ status: number | null; message: string } | null>(null);
  const [tab, setTab] = useState<Tab>('orders');

  useEffect(() => {
    let cancelled = false;
    api
      .me()
      .then((user) => {
        if (!cancelled) setMe(user);
      })
      .catch((e: unknown) => {
        if (!cancelled) {
          setError({
            status: e instanceof ApiError ? e.status : null,
            message: errorMessage(e),
          });
        }
      });
    return () => {
      cancelled = true;
    };
  }, []);

  if (error) {
    // 403 は未登録のアカウント。管理者に登録を依頼するよう案内する。
    const message =
      error.status === 403
        ? 'このアカウントはまだ登録されていません。管理者に登録を依頼してください'
        : error.message;
    return (
      <main>
        <p role="alert" className="error">
          {message}
        </p>
        <a href="/logout">ログアウト</a>
      </main>
    );
  }

  if (me === null) {
    return (
      <main>
        <p>読み込み中...</p>
      </main>
    );
  }

  return (
    <>
      <Header me={me} />
      <nav className="tabs">
        <button
          type="button"
          aria-current={tab === 'orders' ? 'page' : undefined}
          onClick={() => setTab('orders')}
        >
          注文
        </button>
        {(me.role === 'admin' || me.role === 'manager') && (
          <button
            type="button"
            aria-current={tab === 'users' ? 'page' : undefined}
            onClick={() => setTab('users')}
          >
            ユーザ管理
          </button>
        )}
      </nav>
      <main>{tab === 'orders' ? <OrdersPage role={me.role} /> : <UsersPage me={me} />}</main>
    </>
  );
}
