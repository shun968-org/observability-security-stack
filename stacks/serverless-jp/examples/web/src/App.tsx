import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from 'react';
import { CODE_USER_NOT_REGISTERED, SESSION_EXPIRED_MESSAGE } from './api/client';
import { ErrorNotice } from './components/ErrorNotice';
import { Header } from './components/Header';
import { ReloginContext } from './components/ReloginContext';
import { LoginPage } from './features/auth/LoginPage';
import type { Session } from './features/auth/session';
import { useMe } from './features/auth/useMe';
import { OrdersPage } from './features/orders/OrdersPage';
import { UsersPage } from './features/users/UsersPage';

type Tab = 'orders' | 'users';

function tabFromHash(hash: string): Tab | null {
  if (hash === '#orders') return 'orders';
  if (hash === '#users') return 'users';
  return null;
}

interface AppProps {
  session: Session;
}

type AuthState = 'checking' | 'signed-in' | 'signed-out';

function Loading() {
  return (
    <>
      <a className="skip-link" href="#main">
        本文へスキップ
      </a>
      <main id="main" className="app-main" aria-busy="true">
        <p role="status">読み込み中…</p>
      </main>
    </>
  );
}

// アプリ全体。サインインしていなければログイン画面を、していれば業務の画面を出す。
export function App({ session }: AppProps) {
  const [state, setState] = useState<AuthState>('checking');
  const [notice, setNotice] = useState('');

  useEffect(() => {
    let cancelled = false;
    session
      .idToken()
      .then((token) => {
        if (!cancelled) setState(token === null ? 'signed-out' : 'signed-in');
      })
      .catch(() => {
        if (!cancelled) setState('signed-out');
      });
    return () => {
      cancelled = true;
    };
  }, [session]);

  // Cognito への失効の依頼に失敗しても、手元のトークンは消えているので画面は戻す。
  const leave = useCallback(
    (message: string) => {
      setNotice(message);
      setState('signed-out');
      session.signOut().catch(() => {});
    },
    [session],
  );
  const relogin = useCallback(() => leave(SESSION_EXPIRED_MESSAGE), [leave]);
  const signOut = useCallback(() => leave('ログアウトしました'), [leave]);

  if (state === 'checking') return <Loading />;
  if (state === 'signed-out') {
    return (
      <LoginPage session={session} notice={notice} onSignedIn={() => setState('signed-in')} />
    );
  }
  return (
    <ReloginContext value={relogin}>
      <Workspace onSignOut={signOut} />
    </ReloginContext>
  );
}

// 業務の画面。ログイン中のユーザを /api/me から取得し、タブで注文とユーザ管理を切り替える。
function Workspace({ onSignOut }: { onSignOut: () => void }) {
  const { me, error, reload } = useMe();
  const [tab, setTab] = useState<Tab>(() =>
    tabFromHash(window.location.hash) === 'users' ? 'users' : 'orders',
  );
  const canManageUsers = me?.role === 'admin' || me?.role === 'manager';
  const activeTab: Tab = tab === 'users' && !canManageUsers ? 'orders' : tab;
  const panelRef = useRef<HTMLDivElement>(null);
  const tabRefs = useRef<Partial<Record<Tab, HTMLButtonElement | null>>>({});
  const shouldFocusHeading = useRef(false);

  // ログイン後に URL のハッシュからタブを決める。権限がないタブは注文に戻す。
  useEffect(() => {
    if (!me) return;
    const fromHash = tabFromHash(window.location.hash);
    const next: Tab = fromHash === 'users' && !canManageUsers ? 'orders' : (fromHash ?? 'orders');
    setTab(next);
    const desired = `#${next}`;
    if (window.location.hash !== desired) {
      window.history.replaceState(
        null,
        '',
        `${window.location.pathname}${window.location.search}${desired}`,
      );
    }
  }, [me, canManageUsers]);

  // 戻る・進むやハッシュの直接変更に合わせてタブを切り替える。
  useEffect(() => {
    function handleHashChange() {
      if (!me) return;
      const fromHash = tabFromHash(window.location.hash) ?? 'orders';
      setTab(fromHash === 'users' && !canManageUsers ? 'orders' : fromHash);
    }
    window.addEventListener('hashchange', handleHashChange);
    return () => window.removeEventListener('hashchange', handleHashChange);
  }, [me, canManageUsers]);

  useEffect(() => {
    if (!shouldFocusHeading.current) return;
    shouldFocusHeading.current = false;
    panelRef.current?.querySelector<HTMLElement>('h2')?.focus();
  }, [tab]);

  function activateTab(next: Tab, focusHeading: boolean) {
    if (next === activeTab) {
      if (focusHeading) panelRef.current?.querySelector<HTMLElement>('h2')?.focus();
      return;
    }
    shouldFocusHeading.current = focusHeading;
    setTab(next);
    const desired = `#${next}`;
    if (window.location.hash !== desired) {
      window.location.hash = desired;
    }
  }

  function handleTabListKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    const tabs: Tab[] = canManageUsers ? ['orders', 'users'] : ['orders'];
    const index = tabs.indexOf(activeTab);
    let nextIndex: number | null = null;
    if (event.key === 'ArrowRight') nextIndex = (index + 1) % tabs.length;
    else if (event.key === 'ArrowLeft') nextIndex = (index - 1 + tabs.length) % tabs.length;
    else if (event.key === 'Home') nextIndex = 0;
    else if (event.key === 'End') nextIndex = tabs.length - 1;
    if (nextIndex === null) return;
    event.preventDefault();
    const next = tabs[nextIndex];
    activateTab(next, false);
    tabRefs.current[next]?.focus();
  }

  if (error) {
    // 未登録のアカウントには、管理者に登録を依頼するよう案内する。
    // WAF や API Gateway も 403 を返すので、ステータスではなく API が付けるコードで見分ける。
    const message =
      error.code === CODE_USER_NOT_REGISTERED
        ? 'このアカウントはまだ登録されていません。管理者に登録を依頼してください'
        : error.message;
    return (
      <>
        <a className="skip-link" href="#main">
          本文へスキップ
        </a>
        <main id="main" className="app-main">
          <h1>注文・ユーザ管理</h1>
          <h2 tabIndex={-1}>読み込みに失敗しました</h2>
          <ErrorNotice error={{ ...error, message }} />
          <div className="error-actions">
            <button
              type="button"
              className="secondary"
              onClick={reload}
            >
              再試行
            </button>
            <button type="button" className="secondary" onClick={onSignOut}>
              ログアウト
            </button>
          </div>
        </main>
      </>
    );
  }

  if (me === null) return <Loading />;

  return (
    <>
      <a className="skip-link" href="#main">
        本文へスキップ
      </a>
      <Header me={me} onSignOut={onSignOut} />
      <nav className="tabs-nav" aria-label="画面の切り替え">
        <div className="tabs" role="tablist" aria-label="画面の切り替え" onKeyDown={handleTabListKeyDown}>
          <button
            type="button"
            role="tab"
            id="tab-orders"
            aria-selected={activeTab === 'orders'}
            aria-controls="panel-orders"
            tabIndex={activeTab === 'orders' ? 0 : -1}
            ref={(element) => {
              tabRefs.current.orders = element;
            }}
            onClick={() => activateTab('orders', true)}
          >
            注文
          </button>
          {canManageUsers && (
            <button
              type="button"
              role="tab"
              id="tab-users"
              aria-selected={activeTab === 'users'}
              aria-controls="panel-users"
              tabIndex={activeTab === 'users' ? 0 : -1}
              ref={(element) => {
                tabRefs.current.users = element;
              }}
              onClick={() => activateTab('users', true)}
            >
              ユーザ管理
            </button>
          )}
        </div>
      </nav>
      <main id="main">
        <div
          ref={panelRef}
          id={`panel-${activeTab}`}
          role="tabpanel"
          aria-labelledby={`tab-${activeTab}`}
          className="tab-panel"
        >
          {activeTab === 'orders' ? <OrdersPage role={me.role} /> : <UsersPage me={me} />}
        </div>
      </main>
    </>
  );
}
