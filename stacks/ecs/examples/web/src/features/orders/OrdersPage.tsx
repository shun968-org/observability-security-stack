import { useEffect, useId, useState, type FormEvent } from 'react';
import { toErrorState, type ErrorState, type Role } from '../../api/client';
import { createOrder, listOrders, type Order } from './api';
import { ErrorNotice } from '../../components/ErrorNotice';

interface OrdersPageProps {
  role: Role;
}

type SortOrder = 'asc' | 'desc';

function formatUpdatedAt(date: Date): string {
  const hours = String(date.getHours()).padStart(2, '0');
  const minutes = String(date.getMinutes()).padStart(2, '0');
  return `${hours}:${minutes}`;
}

// 注文ページ。一覧を表示し、operator 以上のロールにだけ作成フォームを出す。
export function OrdersPage({ role }: OrdersPageProps) {
  const [orders, setOrders] = useState<Order[] | null>(null);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [item, setItem] = useState('');
  const [itemError, setItemError] = useState<ErrorState | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [statusMessage, setStatusMessage] = useState('');
  const [filter, setFilter] = useState('');
  const [sortOrder, setSortOrder] = useState<SortOrder>('desc');
  const itemErrorId = useId();
  const filterId = useId();
  const sortId = useId();
  const canCreate = role !== 'viewer';

  // 初回・再試行で取得し、別タブから戻ったとき(window の focus)も取り直す。
  // 失敗しても取得済みの一覧は残す。
  useEffect(() => {
    let cancelled = false;
    function load() {
      listOrders()
        .then((list) => {
          if (cancelled) return;
          setOrders(list);
          setUpdatedAt(new Date());
          setListError(null);
        })
        .catch((e: unknown) => {
          if (cancelled) return;
          setListError(toErrorState(e));
        });
    }
    load();
    window.addEventListener('focus', load);
    return () => {
      cancelled = true;
      window.removeEventListener('focus', load);
    };
  }, [reloadKey]);

  function retry() {
    setListError(null);
    setReloadKey((key) => key + 1);
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setStatusMessage('');
    const trimmed = item.trim();
    if (!trimmed) {
      setItemError({ status: null, message: '品目を入力してください' });
      return;
    }
    setItemError(null);
    setSubmitting(true);
    try {
      const created = await createOrder(trimmed);
      setOrders((prev) => [created, ...(prev ?? [])]);
      setItem('');
      setStatusMessage(`注文 ${created.id} を作成しました`);
    } catch (e: unknown) {
      setItemError(toErrorState(e));
    } finally {
      setSubmitting(false);
    }
  }

  const keyword = filter.trim().toLowerCase();
  const visibleOrders = (orders ?? [])
    .filter((order) => order.item.toLowerCase().includes(keyword))
    .sort((a, b) => {
      const compared = a.id.localeCompare(b.id, undefined, { numeric: true });
      return sortOrder === 'asc' ? compared : -compared;
    });
  const countLabel =
    orders === null
      ? ''
      : keyword
        ? `全 ${orders.length} 件中 ${visibleOrders.length} 件`
        : `${orders.length} 件`;

  return (
    <section aria-busy={orders === null && !listError}>
      <div className="section-heading">
        <h2 tabIndex={-1}>注文</h2>
        {orders !== null && (
          <div className="list-meta">
            <span className="list-count">{countLabel}</span>
            {updatedAt && (
              <span className="last-updated">最終更新 {formatUpdatedAt(updatedAt)}</span>
            )}
          </div>
        )}
      </div>
      {listError && (
        <div className="error-block">
          <ErrorNotice error={listError} />
          <button type="button" className="secondary" onClick={retry}>
            再試行
          </button>
        </div>
      )}
      {canCreate && (
        <form className="order-form" onSubmit={handleSubmit} noValidate>
          <div className="form-field">
            <label htmlFor="order-item">品目</label>
            <input
              id="order-item"
              type="text"
              value={item}
              onChange={(e) => setItem(e.target.value)}
              aria-invalid={itemError ? true : undefined}
              aria-describedby={itemError ? itemErrorId : undefined}
            />
            {itemError && (
              <ErrorNotice id={itemErrorId} error={itemError} className="error field-error" />
            )}
          </div>
          <button
            type="submit"
            className="primary"
            disabled={submitting}
            aria-busy={submitting || undefined}
          >
            {submitting ? '作成中...' : '注文を作成'}
          </button>
        </form>
      )}
      {statusMessage && (
        <p role="status" aria-live="polite" className="status-message">
          {statusMessage}
        </p>
      )}
      {orders === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : (
        <>
          {orders.length > 0 && (
            <div className="list-toolbar">
              <div className="form-field">
                <label htmlFor={filterId}>品目で絞り込み</label>
                <input
                  id={filterId}
                  type="search"
                  value={filter}
                  onChange={(e) => setFilter(e.target.value)}
                  placeholder="品目で絞り込み…"
                />
              </div>
              <div className="form-field">
                <label htmlFor={sortId}>並び順</label>
                <select
                  id={sortId}
                  value={sortOrder}
                  onChange={(e) => setSortOrder(e.target.value as SortOrder)}
                >
                  <option value="desc">新しい順</option>
                  <option value="asc">古い順</option>
                </select>
              </div>
            </div>
          )}
          {orders.length === 0 ? (
            <div className="empty-state">
              <p>注文はありません</p>
              <p className="empty-hint">
                {canCreate
                  ? '上のフォームから最初の注文を作成できます'
                  : '注文が作成されるとここに表示されます'}
              </p>
            </div>
          ) : visibleOrders.length === 0 ? (
            <div className="empty-state">
              <p>該当する注文はありません</p>
              <p className="empty-hint">絞り込みの条件を変えるか、検索語を消してください</p>
            </div>
          ) : (
            <div className="table-wrapper">
              <table>
                <caption className="visually-hidden">注文一覧</caption>
                <thead>
                  <tr>
                    <th scope="col">ID</th>
                    <th scope="col">品目</th>
                  </tr>
                </thead>
                <tbody>
                  {visibleOrders.map((order) => (
                    <tr key={order.id}>
                      <td className="mono">{order.id}</td>
                      <td>{order.item}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </section>
  );
}
