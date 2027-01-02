import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { PASSWORD_POLICY_MESSAGE, SignInError, type Session } from './session';

interface LoginPageProps {
  session: Session;
  onSignedIn: () => void;
  // セッションが切れて戻ってきたときなどに、最初に伝えること。
  notice?: string;
}

type Step = 'credentials' | 'new-password';

// ログイン画面。初回は管理者が決めた仮パスワードで入り、続けて新しいパスワードを決める(ADR-0012)。
export function LoginPage({ session, onSignedIn, notice }: LoginPageProps) {
  const [step, setStep] = useState<Step>('credentials');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmation, setConfirmation] = useState('');
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const headingRef = useRef<HTMLHeadingElement>(null);
  const errorId = useId();
  const policyId = useId();

  // 段階が変わったことが読み上げでも分かるよう、見出しへフォーカスを移す。最初の表示では移さない。
  const shownStep = useRef(step);
  useEffect(() => {
    if (shownStep.current !== step) headingRef.current?.focus();
    shownStep.current = step;
  }, [step]);

  // 仮パスワードで入ったセッションは短時間で切れる。切れたら最初からやり直す。
  function backToCredentials() {
    setNewPassword('');
    setConfirmation('');
    setError('');
    setStep('credentials');
  }

  async function submit(action: () => ReturnType<Session['signIn']>) {
    setSubmitting(true);
    setError('');
    try {
      const next = await action();
      // どちらの段階に進んでも、入力済みのパスワードは画面に残さない。
      setPassword('');
      if (next === 'done') {
        setNewPassword('');
        setConfirmation('');
        onSignedIn();
        return;
      }
      setStep('new-password');
    } catch (e) {
      setError(e instanceof SignInError ? e.message : 'サインインに失敗しました');
    } finally {
      setSubmitting(false);
    }
  }

  function handleCredentials(event: FormEvent) {
    event.preventDefault();
    if (!email.trim() || !password) {
      setError('メールアドレスとパスワードを入力してください');
      return;
    }
    void submit(() => session.signIn(email.trim(), password));
  }

  function handleNewPassword(event: FormEvent) {
    event.preventDefault();
    if (!newPassword) {
      setError('新しいパスワードを入力してください');
      return;
    }
    if (newPassword !== confirmation) {
      setError('確認用のパスワードが一致しません');
      return;
    }
    void submit(() => session.setNewPassword(newPassword));
  }

  const invalid = error ? true : undefined;
  const describedBy = error ? errorId : undefined;

  return (
    <>
      <a className="skip-link" href="#main">
        本文へスキップ
      </a>
      <main id="main" className="login-main">
        <h1>注文・ユーザ管理</h1>
        {notice && step === 'credentials' && (
          <p role="status" className="login-notice">
            {notice}
          </p>
        )}
        <h2 ref={headingRef} tabIndex={-1}>
          {step === 'credentials' ? 'ログイン' : '新しいパスワードの設定'}
        </h2>
        {step === 'credentials' ? (
          <form className="login-form" onSubmit={handleCredentials} noValidate>
            <div className="form-field">
              <label htmlFor="login-email">メールアドレス</label>
              <input
                id="login-email"
                type="email"
                autoComplete="username"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                aria-invalid={invalid}
                aria-describedby={describedBy}
              />
            </div>
            <div className="form-field">
              <label htmlFor="login-password">パスワード</label>
              <input
                id="login-password"
                type="password"
                autoComplete="current-password"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                aria-invalid={invalid}
                aria-describedby={describedBy}
              />
            </div>
            {error && (
              <p id={errorId} role="alert" className="error field-error">
                {error}
              </p>
            )}
            <button
              type="submit"
              className="primary"
              disabled={submitting}
              aria-busy={submitting || undefined}
            >
              {submitting ? 'ログイン中...' : 'ログイン'}
            </button>
            <p className="login-hint">
              アカウントは管理者が作成します。パスワードを忘れたときも管理者に依頼してください。
            </p>
          </form>
        ) : (
          <form className="login-form" onSubmit={handleNewPassword} noValidate>
            <p id={policyId} className="login-hint">
              {PASSWORD_POLICY_MESSAGE}。
            </p>
            {/* パスワード管理ツールが、どのアカウントのパスワードかを判別できるようにする。 */}
            <input type="email" autoComplete="username" value={email} readOnly hidden />
            <div className="form-field">
              <label htmlFor="login-new-password">新しいパスワード</label>
              <input
                id="login-new-password"
                type="password"
                autoComplete="new-password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                aria-invalid={invalid}
                aria-describedby={describedBy ? `${policyId} ${describedBy}` : policyId}
              />
            </div>
            <div className="form-field">
              <label htmlFor="login-confirmation">新しいパスワード(確認)</label>
              <input
                id="login-confirmation"
                type="password"
                autoComplete="new-password"
                value={confirmation}
                onChange={(e) => setConfirmation(e.target.value)}
                aria-invalid={invalid}
                aria-describedby={describedBy}
              />
            </div>
            {error && (
              <p id={errorId} role="alert" className="error field-error">
                {error}
              </p>
            )}
            <button
              type="submit"
              className="primary"
              disabled={submitting}
              aria-busy={submitting || undefined}
            >
              {submitting ? '設定中...' : 'パスワードを設定してログイン'}
            </button>
            <button
              type="button"
              className="secondary"
              disabled={submitting}
              onClick={backToCredentials}
            >
              ログインに戻る
            </button>
          </form>
        )}
      </main>
    </>
  );
}
