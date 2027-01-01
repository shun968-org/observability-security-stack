import { SESSION_EXPIRED_MESSAGE, type ErrorState } from '../api/client';

interface ErrorNoticeProps {
  error: ErrorState;
  id?: string;
  className?: string;
}

// エラーの表示。401 のときは再ログインの導線も出す。
// 再ログインのリンクは現在の URL を再読み込みし、ALB が Google へリダイレクトする。
export function ErrorNotice({ error, id, className = 'error' }: ErrorNoticeProps) {
  if (error.status === 401) {
    return (
      <div id={id} role="alert" className={className}>
        <p className="error-message">{SESSION_EXPIRED_MESSAGE}</p>
        <a href={window.location.href}>再ログイン</a>
      </div>
    );
  }
  return (
    <p id={id} role="alert" className={className}>
      {error.message}
    </p>
  );
}
