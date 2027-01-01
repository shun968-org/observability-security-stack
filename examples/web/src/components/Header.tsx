import { ROLE_LABELS } from '../api/client';
import type { Me } from '../features/auth/api';

interface HeaderProps {
  me: Me;
}

// ヘッダー。ログイン中のユーザ情報とログアウトのリンクを表示する。
// ログイン画面は持たない(ALB の OIDC 認証が未認証のリクエストを Google にリダイレクトする)。
export function Header({ me }: HeaderProps) {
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
          <a className="logout-link" href="/logout">
            ログアウト
          </a>
        </div>
      </div>
    </header>
  );
}
