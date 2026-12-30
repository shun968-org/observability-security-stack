import { ROLE_LABELS, type Me } from '../api';

interface HeaderProps {
  me: Me;
}

// ヘッダー。ログイン中のユーザ情報とログアウトのリンクを表示する。
// ログイン画面は持たない(ALB の OIDC 認証が未認証のリクエストを Google にリダイレクトする)。
export function Header({ me }: HeaderProps) {
  const groups = me.groups.length > 0 ? me.groups.join(', ') : 'なし';
  return (
    <header className="app-header">
      <h1>監視・脅威検知コンソール</h1>
      <div className="user-info">
        <span>{me.email}</span>
        <span>ロール: {ROLE_LABELS[me.role]}</span>
        <span>所属グループ: {groups}</span>
        <a href="/logout">ログアウト</a>
      </div>
    </header>
  );
}
