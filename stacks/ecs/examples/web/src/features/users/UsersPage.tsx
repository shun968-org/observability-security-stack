import {
  useEffect,
  useId,
  useRef,
  useState,
  type ChangeEvent,
  type FormEvent,
  type KeyboardEvent,
} from 'react';
import { ALL_ROLES, ROLE_LABELS, toErrorState, type ErrorState, type Role } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import type { Me } from '../../api/client';
import {
  addUserGroup,
  deleteUser,
  listUsers,
  removeUserGroup,
  resendInvite,
  updateUserRole,
  type User,
} from './api';

interface UsersPageProps {
  me: Me;
}

function formatUpdatedAt(date: Date): string {
  const hours = String(date.getHours()).padStart(2, '0');
  const minutes = String(date.getMinutes()).padStart(2, '0');
  return `${hours}:${minutes}`;
}

// ユーザ管理ページ。admin と manager だけが使える。viewer / operator には権限がない旨を出す。
export function UsersPage({ me }: UsersPageProps) {
  if (me.role !== 'admin' && me.role !== 'manager') {
    return (
      <section>
        <h2 tabIndex={-1}>ユーザ管理</h2>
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
  busyLabel: string;
  busy: boolean;
  trigger: HTMLElement | null;
  onConfirm: () => void;
  onCancel: () => void;
}

// 破壊的な操作や新規作成の前に出す確認ダイアログ。フォーカスを中に閉じ、閉じたら元の要素に戻す。
function ConfirmDialog({
  title,
  description,
  confirmLabel,
  busyLabel,
  busy,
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
      if (busy) return;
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
          <button
            type="button"
            ref={cancelRef}
            className="secondary"
            onClick={onCancel}
            disabled={busy}
          >
            キャンセル
          </button>
          <button
            type="button"
            className="danger"
            onClick={onConfirm}
            disabled={busy}
            aria-busy={busy || undefined}
          >
            {busy ? busyLabel : confirmLabel}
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
  | { kind: 'role'; email: string; role: Role; trigger: HTMLElement }
  | { kind: 'addGroup'; email: string; group: string; trigger: HTMLElement };

type ActionResult = { ok: true } | { ok: false; error: ErrorState };

const NEW_GROUP_OPTION = '__new_group__';

interface UserRowProps {
  user: User;
  me: Me;
  groupSuggestions: string[];
  onRoleChange: (email: string, role: Role) => Promise<ActionResult>;
  onAddGroup: (email: string, group: string) => Promise<ActionResult>;
  onRemoveGroup: (email: string, group: string) => Promise<ActionResult>;
  onDelete: (email: string) => Promise<ActionResult>;
  onResendInvite: (email: string) => Promise<ActionResult>;
}

// 1 ユーザ分の行。ロールと権限に応じて操作を出す。
function UserRow({
  user,
  me,
  groupSuggestions,
  onRoleChange,
  onAddGroup,
  onRemoveGroup,
  onDelete,
  onResendInvite,
}: UserRowProps) {
  const [addingNewGroup, setAddingNewGroup] = useState(false);
  const [newGroup, setNewGroup] = useState('');
  const [addGroupError, setAddGroupError] = useState<ErrorState | null>(null);
  const [addingGroup, setAddingGroup] = useState(false);
  const [changingRole, setChangingRole] = useState(false);
  const [roleError, setRoleError] = useState<ErrorState | null>(null);
  const [removeError, setRemoveError] = useState<ErrorState | null>(null);
  const [deleteError, setDeleteError] = useState<ErrorState | null>(null);
  const [resendingInvite, setResendingInvite] = useState(false);
  const [resendError, setResendError] = useState<ErrorState | null>(null);
  const [confirm, setConfirm] = useState<PendingConfirm | null>(null);
  const [confirmBusy, setConfirmBusy] = useState(false);
  const baseId = useId();
  const addGroupErrorId = `${baseId}-group-error`;
  const roleErrorId = `${baseId}-role-error`;
  const removeErrorId = `${baseId}-remove-error`;
  const deleteErrorId = `${baseId}-delete-error`;
  const resendErrorId = `${baseId}-resend-error`;
  const addButtonRef = useRef<HTMLButtonElement>(null);
  const isSelf = user.email === me.email;
  const isAdmin = me.role === 'admin';
  const isManager = me.role === 'manager';
  // 既存グループが 1 つもなければ最初から新しいグループ名の入力欄を出す。
  const showNewGroupInput = groupSuggestions.length === 0 || addingNewGroup;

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

  async function applyRoleChange(email: string, role: Role) {
    setRoleError(null);
    setChangingRole(true);
    try {
      const result = await onRoleChange(email, role);
      if (!result.ok) setRoleError(result.error);
    } finally {
      setChangingRole(false);
    }
  }

  async function applyAddGroup(email: string, group: string) {
    setAddingGroup(true);
    setAddGroupError(null);
    try {
      const result = await onAddGroup(email, group);
      if (result.ok) {
        setNewGroup('');
        setAddingNewGroup(false);
      } else {
        setAddGroupError(result.error);
      }
    } finally {
      setAddingGroup(false);
    }
  }

  async function applyRemoveGroup(email: string, group: string) {
    setRemoveError(null);
    const result = await onRemoveGroup(email, group);
    if (!result.ok) setRemoveError(result.error);
  }

  async function applyDelete(email: string) {
    setDeleteError(null);
    const result = await onDelete(email);
    if (!result.ok) setDeleteError(result.error);
  }

  function handleRoleSelect(event: ChangeEvent<HTMLSelectElement>) {
    const role = event.target.value as Role;
    // 権限の昇格・付与になる admin / manager への変更だけ確認する。
    if (role === 'admin' || role === 'manager') {
      setConfirm({ kind: 'role', email: user.email, role, trigger: event.currentTarget });
    } else {
      void applyRoleChange(user.email, role);
    }
  }

  // 既存グループはプルダウンで選んだ時点で追加する。追加中・失敗後も値は空に戻す。
  function handleGroupSelectChange(event: ChangeEvent<HTMLSelectElement>) {
    const value = event.target.value;
    setAddGroupError(null);
    if (value === NEW_GROUP_OPTION) {
      setAddingNewGroup(true);
      return;
    }
    if (!value) return;
    void applyAddGroup(user.email, value);
  }

  function handleAddGroupSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const trimmed = newGroup.trim();
    if (!trimmed) {
      setAddGroupError({ status: null, message: 'グループ名を入力してください' });
      return;
    }
    setAddGroupError(null);
    // 候補にない名前は新しいグループを作ることになるので確認する。
    if (!groupSuggestions.includes(trimmed)) {
      setConfirm({
        kind: 'addGroup',
        email: user.email,
        group: trimmed,
        trigger: addButtonRef.current ?? event.currentTarget,
      });
      return;
    }
    void applyAddGroup(user.email, trimmed);
  }

  async function handleConfirm() {
    if (!confirm || confirmBusy) return;
    const pending = confirm;
    setConfirmBusy(true);
    try {
      if (pending.kind === 'delete') {
        await applyDelete(pending.email);
      } else if (pending.kind === 'removeGroup') {
        await applyRemoveGroup(pending.email, pending.group);
      } else if (pending.kind === 'addGroup') {
        await applyAddGroup(pending.email, pending.group);
      } else {
        await applyRoleChange(pending.email, pending.role);
      }
    } finally {
      setConfirmBusy(false);
      setConfirm(null);
    }
  }

  const dialogTitle =
    confirm?.kind === 'delete'
      ? 'ユーザーを削除'
      : confirm?.kind === 'removeGroup'
        ? 'グループから外す'
        : confirm?.kind === 'addGroup'
          ? '新しいグループを作成'
          : 'ロールを変更';

  const dialogDescription =
    confirm?.kind === 'delete'
      ? `${confirm.email} を削除しますか？この操作は取り消せません。`
      : confirm?.kind === 'removeGroup'
        ? `${confirm.email} をグループ「${confirm.group}」から外しますか？`
        : confirm?.kind === 'addGroup'
          ? `新しいグループ「${confirm.group}」を作成します。よろしいですか？`
          : confirm?.kind === 'role'
            ? `${confirm.email} のロールを「${ROLE_LABELS[confirm.role]}」に変更しますか？`
            : '';

  const dialogConfirmLabel =
    confirm?.kind === 'delete'
      ? '削除する'
      : confirm?.kind === 'removeGroup'
        ? '外す'
        : confirm?.kind === 'addGroup'
          ? '作成する'
          : '変更する';

  const dialogBusyLabel =
    confirm?.kind === 'delete'
      ? '削除中...'
      : confirm?.kind === 'removeGroup'
        ? '除籍中...'
        : confirm?.kind === 'addGroup'
          ? '作成中...'
          : '変更中...';

  return (
    <tr>
      <td data-label="メール" className="mono">
        {user.email}
      </td>
      <td data-label="ロール">
        <div className="role-cell">
          <span className={`role-badge role-${user.role}`}>{ROLE_LABELS[user.role]}</span>
          {roleOptions ? (
            <select
              aria-label={`${user.email} のロールを変更`}
              value={user.role}
              onChange={handleRoleSelect}
              disabled={changingRole}
              aria-busy={changingRole || undefined}
              aria-invalid={roleError ? true : undefined}
              aria-describedby={roleError ? roleErrorId : undefined}
            >
              {roleOptions.map((role) => (
                <option key={role} value={role}>
                  {ROLE_LABELS[role]}
                </option>
              ))}
            </select>
          ) : (
            noOperationsReason && <span className="reason role-reason">{noOperationsReason}</span>
          )}
        </div>
        {roleError && (
          <ErrorNotice id={roleErrorId} error={roleError} className="error field-error" />
        )}
      </td>
      <td data-label="グループ">
        {user.groups.length === 0 ? (
          <p className="group-empty">グループなし</p>
        ) : (
          <ul className="group-list">
            {user.groups.map((group) => (
              <li key={group}>
                <span className="group-chip">
                  <span className="group-chip-label mono">{group}</span>
                  {canRemoveGroup(group) && (
                    <button
                      type="button"
                      className="group-chip-remove"
                      aria-label={`${user.email} を ${group} から外す`}
                      aria-describedby={removeError ? removeErrorId : undefined}
                      onClick={(event) =>
                        setConfirm({
                          kind: 'removeGroup',
                          email: user.email,
                          group,
                          trigger: event.currentTarget,
                        })
                      }
                    >
                      <span aria-hidden="true">✕</span>
                    </button>
                  )}
                </span>
              </li>
            ))}
          </ul>
        )}
        {removeError && (
          <ErrorNotice id={removeErrorId} error={removeError} className="error field-error" />
        )}
        {isAdmin && !isSelf && (
          <>
            <form className="group-form" onSubmit={handleAddGroupSubmit} noValidate>
              <div className="group-form-row">
                {showNewGroupInput ? (
                  <>
                    <input
                      type="text"
                      aria-label={`${user.email} に追加するグループ`}
                      placeholder="新しいグループ名"
                      value={newGroup}
                      onChange={(e) => {
                        setNewGroup(e.target.value);
                        setAddGroupError(null);
                      }}
                      aria-invalid={addGroupError ? true : undefined}
                      aria-describedby={addGroupError ? addGroupErrorId : undefined}
                    />
                    <button
                      type="submit"
                      ref={addButtonRef}
                      className="group-add"
                      aria-label={`${user.email} にグループを追加`}
                      disabled={addingGroup}
                      aria-busy={addingGroup || undefined}
                    >
                      {addingGroup ? '追加中...' : '＋ 追加'}
                    </button>
                  </>
                ) : (
                  <select
                    aria-label={`${user.email} に追加するグループ`}
                    value=""
                    onChange={handleGroupSelectChange}
                    disabled={addingGroup}
                    aria-busy={addingGroup || undefined}
                    aria-invalid={addGroupError ? true : undefined}
                    aria-describedby={addGroupError ? addGroupErrorId : undefined}
                  >
                    <option value="" disabled hidden>
                      グループを追加…
                    </option>
                    {groupSuggestions.map((group) => (
                      <option key={group} value={group}>
                        {group}
                      </option>
                    ))}
                    <option value={NEW_GROUP_OPTION}>新しいグループを入力…</option>
                  </select>
                )}
              </div>
            </form>
            {addGroupError && (
              <ErrorNotice id={addGroupErrorId} error={addGroupError} className="error field-error" />
            )}
          </>
        )}
      </td>
      <td data-label="操作" className="actions-cell">
        {isAdmin && !isSelf && (
          <button
            type="button"
            className="secondary"
            aria-label={`${user.email} に招待メールを再送`}
            aria-describedby={resendError ? resendErrorId : undefined}
            disabled={resendingInvite}
            aria-busy={resendingInvite || undefined}
            onClick={async () => {
              setResendError(null);
              setResendingInvite(true);
              const result = await onResendInvite(user.email);
              setResendingInvite(false);
              if (!result.ok) setResendError(result.error);
            }}
          >
            {resendingInvite ? '再送中...' : '招待メールを再送'}
          </button>
        )}
        {resendError && (
          <ErrorNotice id={resendErrorId} error={resendError} className="error field-error" />
        )}
        {!noOperationsReason && isAdmin && !isSelf && (
          <button
            type="button"
            className="danger"
            aria-label={`${user.email} を削除`}
            aria-describedby={deleteError ? deleteErrorId : undefined}
            onClick={(event) =>
              setConfirm({
                kind: 'delete',
                email: user.email,
                trigger: event.currentTarget,
              })
            }
          >
            ユーザーを削除
          </button>
        )}
        {deleteError && (
          <ErrorNotice id={deleteErrorId} error={deleteError} className="error field-error" />
        )}
        {confirm && (
          <ConfirmDialog
            title={dialogTitle}
            description={dialogDescription}
            confirmLabel={dialogConfirmLabel}
            busyLabel={dialogBusyLabel}
            busy={confirmBusy}
            trigger={confirm.trigger}
            onConfirm={() => {
              void handleConfirm();
            }}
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
  onStatus: (message: string) => void;
}

// 未登録ユーザーを登録するフォーム。admin だけに表示する。
function RegisterForm({ onRegistered, onStatus }: RegisterFormProps) {
  const [email, setEmail] = useState('');
  const [role, setRole] = useState<Role>('viewer');
  const [emailError, setEmailError] = useState<string | null>(null);
  const [submitError, setSubmitError] = useState<ErrorState | null>(null);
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
    onStatus('');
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
      const user = await updateUserRole(trimmed, role);
      onRegistered(user);
      setEmail('');
      setRole('viewer');
      onStatus(
        user.invite_sent === false
          ? `${user.email} を登録しましたが、招待メールを送信できませんでした。一覧から再送できます。`
          : `${user.email} を登録し、招待メールを送信しました`,
      );
    } catch (e: unknown) {
      setSubmitError(toErrorState(e));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <section className="register-section" aria-labelledby={headingId}>
      <h3 id={headingId}>ユーザーを登録</h3>
      <p className="register-hint">
        登録すると、そのメールアドレスに招待メールを送信します。相手はメールの URL から Google
        アカウントでログインします。
      </p>
      <form className="register-form" onSubmit={handleSubmit} noValidate>
        <div className="form-field">
          <label htmlFor={emailId}>メールアドレス</label>
          <input
            id={emailId}
            type="email"
            name="email"
            autoComplete="off"
            spellCheck={false}
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            aria-invalid={emailError || submitError ? true : undefined}
            aria-describedby={describedBy}
          />
          {emailError && (
            <p id={emailErrorId} className="error field-error">
              {emailError}
            </p>
          )}
          {submitError && (
            <ErrorNotice id={submitErrorId} error={submitError} className="error field-error" />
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
        <button
          type="submit"
          className="primary"
          disabled={submitting}
          aria-busy={submitting || undefined}
        >
          {submitting ? '登録中...' : 'ユーザーを登録'}
        </button>
      </form>
    </section>
  );
}

// ユーザ一覧と操作。API の呼び出しと状態の更新をここでまとめる。
function UserManagement({ me }: { me: Me }) {
  const [users, setUsers] = useState<User[] | null>(null);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [statusMessage, setStatusMessage] = useState('');
  const [filter, setFilter] = useState('');
  const [sortOrder, setSortOrder] = useState<'asc' | 'desc'>('asc');
  const filterId = useId();
  const sortId = useId();
  const headingRef = useRef<HTMLHeadingElement>(null);
  const tableRef = useRef<HTMLTableElement>(null);
  const pendingFocusRef = useRef<{ label: string | null } | null>(null);

  // 初回・再試行で取得し、別タブから戻ったとき(window の focus)も取り直す。
  // 失敗しても取得済みの一覧は残す。
  useEffect(() => {
    let cancelled = false;
    function load() {
      listUsers()
        .then((list) => {
          if (cancelled) return;
          setUsers(list);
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

  // 削除・除籍の後、次の行の同じ操作か見出しへフォーカスを移す。
  useEffect(() => {
    const request = pendingFocusRef.current;
    if (!request) return;
    pendingFocusRef.current = null;
    if (request.label) {
      const buttons = tableRef.current?.querySelectorAll<HTMLElement>('button') ?? [];
      const target = Array.from(buttons).find(
        (button) => button.getAttribute('aria-label') === request.label,
      );
      if (target) {
        target.focus();
        return;
      }
    }
    headingRef.current?.focus();
  }, [users]);

  const roleDescription =
    me.role === 'admin'
      ? 'すべてのユーザーのロール変更・グループの追加と除籍・削除ができます。'
      : '共有グループに所属する閲覧者・オペレーターのロール変更と、共有グループからの除籍ができます。';

  const keyword = filter.trim().toLowerCase();
  const visibleUsers = (users ?? [])
    .filter((user) => user.email.toLowerCase().includes(keyword))
    .sort((a, b) => {
      const compared = a.email.localeCompare(b.email);
      return sortOrder === 'asc' ? compared : -compared;
    });

  const countLabel =
    users === null
      ? ''
      : keyword
        ? `全 ${users.length} 件中 ${visibleUsers.length} 件`
        : `${users.length} 件`;

  const groupSuggestions = Array.from(
    new Set((users ?? []).flatMap((user) => user.groups)),
  ).sort((a, b) => a.localeCompare(b));

  function retry() {
    setListError(null);
    setReloadKey((key) => key + 1);
  }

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

  // 一覧の並び順で、指定した email の次の行の email を返す。
  function nextEmailAfter(email: string): string | null {
    const index = visibleUsers.findIndex((user) => user.email === email);
    if (index === -1 || index + 1 >= visibleUsers.length) return null;
    return visibleUsers[index + 1].email;
  }

  async function handleRoleChange(email: string, role: Role): Promise<ActionResult> {
    setStatusMessage('');
    try {
      const updated = await updateUserRole(email, role);
      replaceUser(updated);
      setStatusMessage(`${email} を${ROLE_LABELS[role]}に変更しました`);
      return { ok: true };
    } catch (e: unknown) {
      return { ok: false, error: toErrorState(e) };
    }
  }

  async function handleAddGroup(email: string, group: string): Promise<ActionResult> {
    setStatusMessage('');
    const trimmed = group.trim();
    try {
      await addUserGroup(email, trimmed);
      setUsers((prev) =>
        (prev ?? []).map((u) =>
          u.email === email && !u.groups.includes(trimmed)
            ? { ...u, groups: [...u.groups, trimmed] }
            : u,
        ),
      );
      setStatusMessage(`${email} にグループ「${trimmed}」を追加しました`);
      return { ok: true };
    } catch (e: unknown) {
      return { ok: false, error: toErrorState(e) };
    }
  }

  async function handleRemoveGroup(email: string, group: string): Promise<ActionResult> {
    setStatusMessage('');
    try {
      await removeUserGroup(email, group);
      const nextEmail = nextEmailAfter(email);
      pendingFocusRef.current = {
        label: nextEmail ? `${nextEmail} を ${group} から外す` : null,
      };
      setUsers((prev) =>
        (prev ?? []).map((u) =>
          u.email === email ? { ...u, groups: u.groups.filter((g) => g !== group) } : u,
        ),
      );
      setStatusMessage(`${email} をグループ「${group}」から外しました`);
      return { ok: true };
    } catch (e: unknown) {
      return { ok: false, error: toErrorState(e) };
    }
  }

  async function handleResendInvite(email: string): Promise<ActionResult> {
    setStatusMessage('');
    try {
      await resendInvite(email);
      setStatusMessage(`${email} に招待メールを再送しました`);
      return { ok: true };
    } catch (e: unknown) {
      return { ok: false, error: toErrorState(e) };
    }
  }

  async function handleDelete(email: string): Promise<ActionResult> {
    setStatusMessage('');
    try {
      await deleteUser(email);
      const nextEmail = nextEmailAfter(email);
      pendingFocusRef.current = {
        label: nextEmail ? `${nextEmail} を削除` : null,
      };
      setUsers((prev) => (prev ?? []).filter((u) => u.email !== email));
      setStatusMessage(`${email} を削除しました`);
      return { ok: true };
    } catch (e: unknown) {
      return { ok: false, error: toErrorState(e) };
    }
  }

  return (
    <section aria-busy={users === null && !listError}>
      <div className="section-heading">
        <h2 ref={headingRef} tabIndex={-1}>
          ユーザ管理
        </h2>
        {users !== null && (
          <div className="list-meta">
            <span className="list-count">{countLabel}</span>
            {updatedAt && (
              <span className="last-updated">最終更新 {formatUpdatedAt(updatedAt)}</span>
            )}
          </div>
        )}
      </div>
      <p className="role-description">{roleDescription}</p>
      {me.role === 'admin' && (
        <RegisterForm onRegistered={addOrReplaceUser} onStatus={setStatusMessage} />
      )}
      {listError && (
        <div className="error-block">
          <ErrorNotice error={listError} />
          <button type="button" className="secondary" onClick={retry}>
            再試行
          </button>
        </div>
      )}
      {statusMessage && (
        <p role="status" aria-live="polite" className="status-message">
          {statusMessage}
        </p>
      )}
      {users === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : users.length === 0 ? (
        <div className="empty-state">
          <p>表示できるユーザーがいません</p>
          {me.role === 'manager' && <p>共有グループに所属するユーザーはいません</p>}
          <p className="empty-hint">
            {me.role === 'admin'
              ? '上のフォームからユーザーを登録できます'
              : '共有グループにユーザーが追加されるとここに表示されます'}
          </p>
        </div>
      ) : (
        <>
          <div className="list-toolbar">
            <div className="form-field">
              <label htmlFor={filterId}>メールで絞り込み</label>
              <input
                id={filterId}
                type="search"
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
                placeholder="メールで絞り込み…"
              />
            </div>
            <div className="form-field">
              <label htmlFor={sortId}>並び順</label>
              <select
                id={sortId}
                value={sortOrder}
                onChange={(e) => setSortOrder(e.target.value as 'asc' | 'desc')}
              >
                <option value="asc">メール昇順</option>
                <option value="desc">メール降順</option>
              </select>
            </div>
          </div>
          {visibleUsers.length === 0 ? (
            <div className="empty-state">
              <p>該当するユーザーはいません</p>
              <p className="empty-hint">絞り込みの条件を変えるか、検索語を消してください</p>
            </div>
          ) : (
            <div className="table-wrapper">
              <table ref={tableRef} className="users-table">
                <caption className="visually-hidden">ユーザー一覧</caption>
                <thead>
                  <tr>
                    <th scope="col">メール</th>
                    <th scope="col">ロール</th>
                    <th scope="col">グループ</th>
                    <th scope="col">操作</th>
                  </tr>
                </thead>
                <tbody>
                  {visibleUsers.map((user) => (
                    <UserRow
                      key={user.email}
                      user={user}
                      me={me}
                      groupSuggestions={groupSuggestions}
                      onRoleChange={handleRoleChange}
                      onAddGroup={handleAddGroup}
                      onRemoveGroup={handleRemoveGroup}
                      onDelete={handleDelete}
                      onResendInvite={handleResendInvite}
                    />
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
