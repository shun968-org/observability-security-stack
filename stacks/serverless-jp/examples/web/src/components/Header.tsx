import { ROLE_LABELS, type Me } from '../api/client';

interface HeaderProps {
  me: Me;
  onSignOut: () => void;
}

// ヘッダー。ログイン中のユーザ情報とログアウトのボタンを表示する。
export function Header({ me, onSignOut }: HeaderProps) {
  return (
    <header className="app-header">
      <div className="header-inner">
        <h1>注文・ユーザ管理</h1>
        <div className="identity-strip">
          <span className="identity-email">{me.email}</span>
          <span className={`role-badge role-${me.role}`}>{ROLE_LABELS[me.role]}</span>
          {me.groups.length > 0 ? (
            <ul className="group-chips" aria-label="所属グループ">
              {me.groups.map((group) => (
                <li key={group} className="group-chip">
                  {group}
                </li>
              ))}
            </ul>
          ) : (
            <span className="identity-groups-empty">グループなし</span>
          )}
          <button type="button" className="logout-link" onClick={onSignOut}>
            ログアウト
          </button>
        </div>
      </div>
    </header>
  );
}
