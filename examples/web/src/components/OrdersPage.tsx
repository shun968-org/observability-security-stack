import { useEffect, useState, type FormEvent } from 'react';
import { api, errorMessage, type Order, type Role } from '../api';

interface OrdersPageProps {
  role: Role;
}

// 注文ページ。一覧を表示し、operator 以上のロールにだけ作成フォームを出す。
export function OrdersPage({ role }: OrdersPageProps) {
  const [orders, setOrders] = useState<Order[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [item, setItem] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const canCreate = role !== 'viewer';

  useEffect(() => {
    let cancelled = false;
    api
      .listOrders()
      .then((list) => {
        if (!cancelled) setOrders(list);
      })
      .catch((e: unknown) => {
        if (!cancelled) setError(errorMessage(e));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSubmitting(true);
    setError(null);
    try {
      const created = await api.createOrder(item);
      setOrders((prev) => [...(prev ?? []), created]);
      setItem('');
    } catch (e: unknown) {
      setError(errorMessage(e));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <section>
      <h2>注文</h2>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {canCreate && (
        <form className="order-form" onSubmit={handleSubmit}>
          <label htmlFor="order-item">品目</label>
          <input
            id="order-item"
            type="text"
            value={item}
            onChange={(e) => setItem(e.target.value)}
          />
          <button type="submit" disabled={submitting}>
            作成
          </button>
        </form>
      )}
      {orders === null ? (
        !error && <p>読み込み中...</p>
      ) : orders.length === 0 ? (
        <p>注文はありません</p>
      ) : (
        <table>
          <thead>
            <tr>
              <th>ID</th>
              <th>品目</th>
            </tr>
          </thead>
          <tbody>
            {orders.map((order) => (
              <tr key={order.id}>
                <td>{order.id}</td>
                <td>{order.item}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}
