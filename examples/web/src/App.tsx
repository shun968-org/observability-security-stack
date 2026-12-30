import { useEffect, useState } from 'react';
import { api, errorMessage, type Me } from './api';
import { Header } from './components/Header';
import { OrdersPage } from './components/OrdersPage';
import { UsersPage } from './components/UsersPage';

type Tab = 'orders' | 'users';

// アプリ全体。ログイン中のユーザを /api/me から取得し、タブで注文とユーザ管理を切り替える。
export function App() {
  const [me, setMe] = useState<Me | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [tab, setTab] = useState<Tab>('orders');

  useEffect(() => {
    let cancelled = false;
    api
      .me()
      .then((user) => {
        if (!cancelled) setMe(user);
      })
      .catch((e: unknown) => {
        if (!cancelled) setError(errorMessage(e));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  if (error) {
    return (
      <main>
        <p role="alert" className="error">
          {error}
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
        <button
          type="button"
          aria-current={tab === 'users' ? 'page' : undefined}
          onClick={() => setTab('users')}
        >
          ユーザ管理
        </button>
      </nav>
      <main>{tab === 'orders' ? <OrdersPage role={me.role} /> : <UsersPage me={me} />}</main>
    </>
  );
}
