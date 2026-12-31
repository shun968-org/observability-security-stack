import {
  useEffect,
  useId,
  useRef,
  useState,
  type ChangeEvent,
  type FormEvent,
  type KeyboardEvent,
} from 'react';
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

interface ConfirmDialogProps {
  title: string;
  description: string;
  confirmLabel: string;
  trigger: HTMLElement | null;
  onConfirm: () => void;
  onCancel: () => void;
}

// 破壊的な操作の前に出す確認ダイアログ。フォーカスを中に閉じ、閉じたら元の要素に戻す。
function ConfirmDialog({
  title,
  description,
  confirmLabel,
  trigger,
  onConfirm,
  onCancel,
}: ConfirmDialogProps) {
  const titleId = useId();
  const descriptionId = useId();
  const dialogRef = useRef<HTMLDivElement>(null);
  const cancelRef = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    cancelRef.current?.focus();
    return () => {
      trigger?.focus();
    };
  }, [trigger]);

  function handleKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === 'Escape') {
      event.preventDefault();
      onCancel();
      return;
    }
    if (event.key !== 'Tab') return;
    const focusables = dialogRef.current?.querySelectorAll<HTMLElement>('button:not(:disabled)');
    if (!focusables || focusables.length === 0) return;
    const first = focusables[0];
    const last = focusables[focusables.length - 1];
    const active = document.activeElement;
    if (event.shiftKey) {
      if (active === first || !dialogRef.current?.contains(active)) {
        event.preventDefault();
        last.focus();
      }
    } else if (active === last || !dialogRef.current?.contains(active)) {
      event.preventDefault();
      first.focus();
    }
  }

  return (
    <div className="dialog-backdrop">
      <div
        ref={dialogRef}
        role="alertdialog"
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={descriptionId}
        className="dialog"
        onKeyDown={handleKeyDown}
      >
        <h3 id={titleId}>{title}</h3>
        <p id={descriptionId}>{description}</p>
        <div className="dialog-actions">
          <button type="button" ref={cancelRef} onClick={onCancel}>
            キャンセル
          </button>
          <button type="button" className="danger" onClick={onConfirm}>
            {confirmLabel}
          </button>
        </div>
      </div>
    </div>
  );
}

// 確認待ちの操作。trigger は閉じたときにフォーカスを戻す要素。
type PendingConfirm =
  | { kind: 'delete'; email: string; trigger: HTMLElement }
  | { kind: 'removeGroup'; email: string; group: string; trigger: HTMLElement }
  | { kind: 'role'; email: string; role: Role; trigger: HTMLElement };

type AddGroupResult = { ok: true } | { ok: false; message: string };

interface UserRowProps {
  user: User;
  me: Me;
  onRoleChange: (email: string, role: Role) => Promise<void>;
  onAddGroup: (email: string, group: string) => Promise<AddGroupResult>;
  onRemoveGroup: (email: string, group: string) => Promise<void>;
  onDelete: (email: string) => Promise<void>;
}

// 1 ユーザ分の行。ロールと権限に応じて操作を出す。
function UserRow({ user, me, onRoleChange, onAddGroup, onRemoveGroup, onDelete }: UserRowProps) {
  const [newGroup, setNewGroup] = useState('');
  const [groupError, setGroupError] = useState<string | null>(null);
  const [addingGroup, setAddingGroup] = useState(false);
  const [confirm, setConfirm] = useState<PendingConfirm | null>(null);
  const isSelf = user.email === me.email;
  const isAdmin = me.role === 'admin';
  const isManager = me.role === 'manager';
  const addGroupId = `add-group-${user.email}`;
  const addGroupErrorId = `add-group-error-${user.email}`;

  // 管理者は自分以外の全員のロールを変えられる。
  // マネージャーは自分以外の viewer / operator のロールだけを変えられる。
  const roleOptions: Role[] | null = isSelf
    ? null
    : isAdmin
      ? ALL_ROLES
      : isManager && (user.role === 'viewer' || user.role === 'operator')
        ? ['viewer', 'operator']
        : null;

  // 操作を出さない行には理由を短く示す。
  const noOperationsReason = isSelf
    ? '自分自身は変更できません'
    : isManager && (user.role === 'admin' || user.role === 'manager')
      ? 'このロールのユーザーは変更できません'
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

  function handleRoleSelect(event: ChangeEvent<HTMLSelectElement>) {
    const role = event.target.value as Role;
    // 権限の昇格・付与になる admin / manager への変更だけ確認する。
    if (role === 'admin' || role === 'manager') {
      setConfirm({ kind: 'role', email: user.email, role, trigger: event.currentTarget });
    } else {
      void onRoleChange(user.email, role);
    }
  }

  async function handleAddGroupSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const trimmed = newGroup.trim();
    if (!trimmed) {
      setGroupError('グループ名を入力してください');
      return;
    }
    setAddingGroup(true);
    setGroupError(null);
    try {
      const result = await onAddGroup(user.email, trimmed);
      if (result.ok) {
        setNewGroup('');
      } else {
        setGroupError(result.message);
      }
    } finally {
      setAddingGroup(false);
    }
  }

  function handleConfirm() {
    if (!confirm) return;
    const pending = confirm;
    setConfirm(null);
    if (pending.kind === 'delete') {
      void onDelete(pending.email);
    } else if (pending.kind === 'removeGroup') {
      void onRemoveGroup(pending.email, pending.group);
    } else {
      void onRoleChange(pending.email, pending.role);
    }
  }

  return (
    <tr>
      <td>{user.email}</td>
      <td>
        {roleOptions ? (
          <select
            aria-label={`${user.email} のロール`}
            value={user.role}
            onChange={handleRoleSelect}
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
                  aria-label={`${user.email} を ${group} から除籍`}
                  onClick={(event) =>
                    setConfirm({
                      kind: 'removeGroup',
                      email: user.email,
                      group,
                      trigger: event.currentTarget,
                    })
                  }
                >
                  除籍
                </button>
              )}
            </li>
          ))}
        </ul>
        {isAdmin && !isSelf && (
          <>
            <form className="group-form" onSubmit={handleAddGroupSubmit}>
              <label htmlFor={addGroupId} className="visually-hidden">
                追加するグループ
              </label>
              <input
                id={addGroupId}
                aria-label="追加するグループ"
                type="text"
                value={newGroup}
                onChange={(e) => setNewGroup(e.target.value)}
                aria-invalid={groupError ? true : undefined}
                aria-describedby={groupError ? addGroupErrorId : undefined}
              />
              <button type="submit" disabled={addingGroup}>
                追加
              </button>
            </form>
            {groupError && (
              <p id={addGroupErrorId} className="error field-error" role="alert">
                {groupError}
              </p>
            )}
          </>
        )}
      </td>
      <td>
        {noOperationsReason ? (
          <span className="reason">{noOperationsReason}</span>
        ) : (
          isAdmin &&
          !isSelf && (
            <button
              type="button"
              aria-label={`${user.email} を削除`}
              onClick={(event) =>
                setConfirm({
                  kind: 'delete',
                  email: user.email,
                  trigger: event.currentTarget,
                })
              }
            >
              削除
            </button>
          )
        )}
        {confirm && (
          <ConfirmDialog
            title={
              confirm.kind === 'delete'
                ? 'ユーザーを削除'
                : confirm.kind === 'removeGroup'
                  ? 'グループから除籍'
                  : 'ロールを変更'
            }
            description={
              confirm.kind === 'delete'
                ? `${confirm.email} を削除しますか？この操作は取り消せません。`
                : confirm.kind === 'removeGroup'
                  ? `${confirm.email} をグループ「${confirm.group}」から除籍しますか？`
                  : `${confirm.email} のロールを「${ROLE_LABELS[confirm.role]}」に変更しますか？`
            }
            confirmLabel={
              confirm.kind === 'delete'
                ? '削除する'
                : confirm.kind === 'removeGroup'
                  ? '除籍する'
                  : '変更する'
            }
            trigger={confirm.trigger}
            onConfirm={handleConfirm}
            onCancel={() => setConfirm(null)}
          />
        )}
      </td>
    </tr>
  );
}

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

interface RegisterFormProps {
  onRegistered: (user: User) => void;
}

// 未登録ユーザーを登録するフォーム。admin だけに表示する。
function RegisterForm({ onRegistered }: RegisterFormProps) {
  const [email, setEmail] = useState('');
  const [role, setRole] = useState<Role>('viewer');
  const [emailError, setEmailError] = useState<string | null>(null);
  const [submitError, setSubmitError] = useState<string | null>(null);
  const [status, setStatus] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const emailId = useId();
  const roleId = useId();
  const emailErrorId = useId();
  const submitErrorId = useId();
  const headingId = useId();

  const describedBy =
    [emailError ? emailErrorId : null, submitError ? submitErrorId : null]
      .filter(Boolean)
      .join(' ') || undefined;

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setStatus('');
    setSubmitError(null);
    const trimmed = email.trim();
    if (!trimmed) {
      setEmailError('メールアドレスを入力してください');
      return;
    }
    if (!EMAIL_PATTERN.test(trimmed)) {
      setEmailError('メールアドレスの形式が正しくありません');
      return;
    }
    setEmailError(null);
    setSubmitting(true);
    try {
      const user = await api.updateUserRole(trimmed, role);
      onRegistered(user);
      setEmail('');
      setRole('viewer');
      setStatus(`${user.email} を登録しました`);
    } catch (e: unknown) {
      setSubmitError(errorMessage(e));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <section className="register-section" aria-labelledby={headingId}>
      <h3 id={headingId}>ユーザーを登録</h3>
      <form className="register-form" onSubmit={handleSubmit} noValidate>
        <div className="form-field">
          <label htmlFor={emailId}>メールアドレス</label>
          <input
            id={emailId}
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            aria-invalid={emailError ? true : undefined}
            aria-describedby={describedBy}
          />
          {emailError && (
            <p id={emailErrorId} className="error field-error">
              {emailError}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={roleId}>ロール</label>
          <select id={roleId} value={role} onChange={(e) => setRole(e.target.value as Role)}>
            {ALL_ROLES.map((r) => (
              <option key={r} value={r}>
                {ROLE_LABELS[r]}
              </option>
            ))}
          </select>
        </div>
        <button type="submit" disabled={submitting}>
          登録
        </button>
      </form>
      {submitError && (
        <p id={submitErrorId} className="error" role="alert">
          {submitError}
        </p>
      )}
      <p role="status">{status}</p>
    </section>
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

  const roleDescription =
    me.role === 'admin'
      ? 'すべてのユーザーのロール変更・グループの追加と除籍・削除ができます。'
      : '共有グループに所属する閲覧者・オペレーターのロール変更と、共有グループからの除籍ができます。';

  function replaceUser(updated: User) {
    setUsers((prev) => (prev ?? []).map((u) => (u.email === updated.email ? updated : u)));
  }

  function addOrReplaceUser(added: User) {
    setUsers((prev) => {
      const list = prev ?? [];
      return list.some((u) => u.email === added.email)
        ? list.map((u) => (u.email === added.email ? added : u))
        : [...list, added];
    });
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

  async function handleAddGroup(email: string, group: string): Promise<AddGroupResult> {
    const trimmed = group.trim();
    try {
      await api.addUserGroup(email, trimmed);
      setUsers((prev) =>
        (prev ?? []).map((u) =>
          u.email === email && !u.groups.includes(trimmed)
            ? { ...u, groups: [...u.groups, trimmed] }
            : u,
        ),
      );
      return { ok: true };
    } catch (e: unknown) {
      return { ok: false, message: errorMessage(e) };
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
      <p className="role-description">{roleDescription}</p>
      {me.role === 'admin' && <RegisterForm onRegistered={addOrReplaceUser} />}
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
