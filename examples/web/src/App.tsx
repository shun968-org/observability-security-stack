import { useEffect, useRef, useState, type KeyboardEvent } from 'react';
import { api, toErrorState, type ErrorState, type Me } from './api';
import { ErrorNotice } from './components/ErrorNotice';
import { Header } from './components/Header';
import { OrdersPage } from './components/OrdersPage';
import { UsersPage } from './components/UsersPage';

type Tab = 'orders' | 'users';

function tabFromHash(hash: string): Tab | null {
  if (hash === '#orders') return 'orders';
  if (hash === '#users') return 'users';
  return null;
}

// アプリ全体。ログイン中のユーザを /api/me から取得し、タブで注文とユーザ管理を切り替える。
export function App() {
  const [me, setMe] = useState<Me | null>(null);
  const [error, setError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [tab, setTab] = useState<Tab>(() =>
    tabFromHash(window.location.hash) === 'users' ? 'users' : 'orders',
  );
  const canManageUsers = me?.role === 'admin' || me?.role === 'manager';
  const activeTab: Tab = tab === 'users' && !canManageUsers ? 'orders' : tab;
  const panelRef = useRef<HTMLDivElement>(null);
  const tabRefs = useRef<Partial<Record<Tab, HTMLButtonElement | null>>>({});
  const shouldFocusHeading = useRef(false);

  // 初回・再試行で取得し、別タブから戻ったとき(window の focus)も取り直す。
  // ロールが変わっていれば、タブの表示や権限のない操作をすぐ追従させる。
  // 権限がなくなっていた(403)ときは、古い me を残さずエラーにする。
  useEffect(() => {
    let cancelled = false;
    setMe(null);
    setError(null);
    function load() {
      api
        .me()
        .then((user) => {
          if (cancelled) return;
          setMe(user);
          setError(null);
        })
        .catch((e: unknown) => {
          if (cancelled) return;
          setMe(null);
          setError(toErrorState(e));
        });
    }
    load();
    window.addEventListener('focus', load);
    return () => {
      cancelled = true;
      window.removeEventListener('focus', load);
    };
  }, [reloadKey]);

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
    // 403 は未登録のアカウント。管理者に登録を依頼するよう案内する。
    const message =
      error.status === 403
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
          <ErrorNotice error={{ status: error.status, message }} />
          <div className="error-actions">
            <button
              type="button"
              className="secondary"
              onClick={() => setReloadKey((key) => key + 1)}
            >
              再試行
            </button>
            <a href="/logout">ログアウト</a>
          </div>
        </main>
      </>
    );
  }

  if (me === null) {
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

  return (
    <>
      <a className="skip-link" href="#main">
        本文へスキップ
      </a>
      <Header me={me} />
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
