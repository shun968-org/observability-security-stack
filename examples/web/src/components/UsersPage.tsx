import { useEffect, useState, type FormEvent } from 'react';
import {
  ALL_ROLES,
  ROLE_LABELS,
  api,
  errorMessage,
  type Me,
  type Role,
  type User,
} from '../api';

interface UsersPageProps {
  me: Me;
}

// ユーザ管理ページ。admin と manager だけが使える。viewer / operator には権限がない旨を出す。
export function UsersPage({ me }: UsersPageProps) {
  if (me.role !== 'admin' && me.role !== 'manager') {
    return (
      <section>
        <h2>ユーザ管理</h2>
        <p role="alert" className="error">
          このページを表示する権限がありません
        </p>
      </section>
    );
  }
  return <UserManagement me={me} />;
}

interface UserRowProps {
  user: User;
  me: Me;
  onRoleChange: (email: string, role: Role) => Promise<void>;
  onAddGroup: (email: string, group: string) => Promise<void>;
  onRemoveGroup: (email: string, group: string) => Promise<void>;
  onDelete: (email: string) => Promise<void>;
}

// 1 ユーザ分の行。ロールと権限に応じて操作を出す。
function UserRow({ user, me, onRoleChange, onAddGroup, onRemoveGroup, onDelete }: UserRowProps) {
  const [newGroup, setNewGroup] = useState('');
  const isSelf = user.email === me.email;
  const isAdmin = me.role === 'admin';
  const isManager = me.role === 'manager';

  // 管理者は自分以外の全員のロールを変えられる。
  // マネージャーは自分以外の viewer / operator のロールだけを変えられる。
  const roleOptions: Role[] | null = isSelf
    ? null
    : isAdmin
      ? ALL_ROLES
      : isManager && (user.role === 'viewer' || user.role === 'operator')
        ? ['viewer', 'operator']
        : null;

  // グループの除籍は、管理者は自分以外の全員、マネージャーは自分が所属するグループで
  // 対象が viewer / operator のときだけできる。
  const canRemoveGroup = (group: string): boolean => {
    if (isSelf) return false;
    if (isAdmin) return true;
    return (
      isManager &&
      (user.role === 'viewer' || user.role === 'operator') &&
      me.groups.includes(group)
    );
  };

  async function handleAddGroup(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    await onAddGroup(user.email, newGroup);
    setNewGroup('');
  }

  return (
    <tr>
      <td>{user.email}</td>
      <td>
        {roleOptions ? (
          <select
            aria-label={`${user.email} のロール`}
            value={user.role}
            onChange={(e) => void onRoleChange(user.email, e.target.value as Role)}
          >
            {roleOptions.map((role) => (
              <option key={role} value={role}>
                {ROLE_LABELS[role]}
              </option>
            ))}
          </select>
        ) : (
          ROLE_LABELS[user.role]
        )}
      </td>
      <td>
        <ul className="group-list">
          {user.groups.map((group) => (
            <li key={group}>
              <span>{group}</span>
              {canRemoveGroup(group) && (
                <button
                  type="button"
                  aria-label={`${group} から除籍`}
                  onClick={() => void onRemoveGroup(user.email, group)}
                >
                  除籍
                </button>
              )}
            </li>
          ))}
        </ul>
        {isAdmin && !isSelf && (
          <form className="group-form" onSubmit={handleAddGroup}>
            <label htmlFor={`add-group-${user.email}`} className="visually-hidden">
              追加するグループ
            </label>
            <input
              id={`add-group-${user.email}`}
              aria-label="追加するグループ"
              type="text"
              value={newGroup}
              onChange={(e) => setNewGroup(e.target.value)}
            />
            <button type="submit">追加</button>
          </form>
        )}
      </td>
      <td>
        {isAdmin && !isSelf && (
          <button type="button" onClick={() => void onDelete(user.email)}>
            削除
          </button>
        )}
      </td>
    </tr>
  );
}

// ユーザ一覧と操作。API の呼び出しと状態の更新をここでまとめる。
function UserManagement({ me }: { me: Me }) {
  const [users, setUsers] = useState<User[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .listUsers()
      .then((list) => {
        if (!cancelled) setUsers(list);
      })
      .catch((e: unknown) => {
        if (!cancelled) setError(errorMessage(e));
      });
    return () => {
      cancelled = true;
    };
  }, []);

  function replaceUser(updated: User) {
    setUsers((prev) => (prev ?? []).map((u) => (u.email === updated.email ? updated : u)));
  }

  async function handleRoleChange(email: string, role: Role) {
    setError(null);
    try {
      const updated = await api.updateUserRole(email, role);
      replaceUser(updated);
    } catch (e: unknown) {
      setError(errorMessage(e));
    }
  }

  async function handleAddGroup(email: string, group: string) {
    const trimmed = group.trim();
    if (!trimmed) return;
    setError(null);
    try {
      await api.addUserGroup(email, trimmed);
      setUsers((prev) =>
        (prev ?? []).map((u) =>
          u.email === email && !u.groups.includes(trimmed)
            ? { ...u, groups: [...u.groups, trimmed] }
            : u,
        ),
      );
    } catch (e: unknown) {
      setError(errorMessage(e));
    }
  }

  async function handleRemoveGroup(email: string, group: string) {
    setError(null);
    try {
      await api.removeUserGroup(email, group);
      setUsers((prev) =>
        (prev ?? []).map((u) =>
          u.email === email ? { ...u, groups: u.groups.filter((g) => g !== group) } : u,
        ),
      );
    } catch (e: unknown) {
      setError(errorMessage(e));
    }
  }

  async function handleDelete(email: string) {
    setError(null);
    try {
      await api.deleteUser(email);
      setUsers((prev) => (prev ?? []).filter((u) => u.email !== email));
    } catch (e: unknown) {
      setError(errorMessage(e));
    }
  }

  return (
    <section>
      <h2>ユーザ管理</h2>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
      {users === null ? (
        !error && <p>読み込み中...</p>
      ) : (
        <table>
          <thead>
            <tr>
              <th>メール</th>
              <th>ロール</th>
              <th>グループ</th>
              <th>操作</th>
            </tr>
          </thead>
          <tbody>
            {users.map((user) => (
              <UserRow
                key={user.email}
                user={user}
                me={me}
                onRoleChange={handleRoleChange}
                onAddGroup={handleAddGroup}
                onRemoveGroup={handleRemoveGroup}
                onDelete={handleDelete}
              />
            ))}
          </tbody>
        </table>
      )}
    </section>
  );
}
