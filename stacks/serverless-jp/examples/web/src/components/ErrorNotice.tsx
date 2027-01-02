import { useContext } from 'react';
import { SESSION_EXPIRED_MESSAGE, type ErrorState } from '../api/client';
import { ReloginContext } from './ReloginContext';

interface ErrorNoticeProps {
  error: ErrorState;
  id?: string;
  className?: string;
}

// エラーの表示。401 のときは再ログインの導線も出す。
export function ErrorNotice({ error, id, className = 'error' }: ErrorNoticeProps) {
  const relogin = useContext(ReloginContext);
  if (error.status === 401) {
    return (
      <div id={id} role="alert" className={className}>
        <p className="error-message">{SESSION_EXPIRED_MESSAGE}</p>
        <button type="button" className="secondary" onClick={relogin}>
          再ログイン
        </button>
      </div>
    );
  }
  return (
    <p id={id} role="alert" className={className}>
      {error.message}
    </p>
  );
}
