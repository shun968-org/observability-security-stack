// Cognito のユーザープールへのサインインとトークンの管理(ADR-0012)。
// 通常のサインインは SRP なので、パスワードを送らない。初回に決める新しいパスワードだけは、
// Cognito に TLS で送る。どちらも自分たちの API には送らない。
import { CognitoAuth, CognitoAuthError, sessionStorageAdapter } from 'amazon-cognito-identity-js';

// サインインの次の段階。new-password は、管理者が決めた仮パスワードの変更が要ることを表す。
export type SignInStep = 'done' | 'new-password';

// 画面に表示する文言を持つサインインのエラー。
export class SignInError extends Error {
  constructor(message: string) {
    super(message);
    this.name = 'SignInError';
  }
}

// 画面が使うセッションの操作。テストでは偽物に差し替える。
export interface Session {
  // 有効な ID トークンを返す。期限が近ければ更新し、サインインしていなければ null。
  idToken: () => Promise<string | null>;
  signIn: (email: string, password: string) => Promise<SignInStep>;
  setNewPassword: (password: string) => Promise<SignInStep>;
  signOut: () => Promise<void>;
}

export interface CognitoConfig {
  userPoolId: string;
  clientId: string;
  // テスト用。省略すると東京リージョンなど、ユーザープールのリージョンの Cognito に送る。
  endpoint?: string;
}

export const PASSWORD_POLICY_MESSAGE =
  'パスワードは 12 文字以上で、英大文字、英小文字、数字、記号をそれぞれ含めてください';
const RESET_MESSAGE = 'パスワードの再設定が必要です。管理者に依頼してください';

// Cognito のエラーを、利用者が次にすることが分かる文言に変える。
// メールアドレスが登録済みかどうかは伝えない。
function toSignInError(error: unknown): SignInError {
  const name = error instanceof CognitoAuthError ? error.name : '';
  switch (name) {
    case 'NotAuthorizedException':
    case 'UserNotFoundException':
      return new SignInError('メールアドレスかパスワードが違います');
    case 'InvalidPasswordException':
    case 'PasswordHistoryPolicyViolationException':
      return new SignInError(PASSWORD_POLICY_MESSAGE);
    case 'PasswordResetRequiredException':
    case 'UserNotConfirmedException':
      return new SignInError(RESET_MESSAGE);
    case 'TooManyRequestsException':
    case 'TooManyFailedAttemptsException':
    case 'LimitExceededException':
      return new SignInError('試行回数が多すぎます。しばらく待ってからやり直してください');
    case 'NetworkError':
    case 'RequestTimeoutError':
      return new SignInError('ネットワークに接続できません。接続を確認して再試行してください');
    case 'SignInRestartRequiredException':
    case 'SignInException':
      return new SignInError('時間が経ったため、最初からサインインし直してください');
    default:
      return new SignInError('サインインに失敗しました。時間をおいて再試行してください');
  }
}

export function createCognitoSession(config: CognitoConfig): Session {
  // トークンは sessionStorage に置き、タブを閉じたら消えるようにする。タブ間では共有しない。
  const auth = new CognitoAuth(
    { ...config, tokenStorage: sessionStorageAdapter },
    undefined,
    false,
  );

  function toStep(output: Awaited<ReturnType<CognitoAuth['signIn']>>): SignInStep {
    switch (output.nextStep.signInStep) {
      case 'DONE':
        return 'done';
      case 'CONFIRM_SIGN_IN_WITH_NEW_PASSWORD_REQUIRED':
        return 'new-password';
      case 'RESET_PASSWORD':
      case 'CONFIRM_SIGN_UP':
        throw new SignInError(RESET_MESSAGE);
      default:
        throw new SignInError('この画面では対応していないサインインの方法です。管理者に連絡してください');
    }
  }

  async function run(action: () => ReturnType<CognitoAuth['signIn']>): Promise<SignInStep> {
    let output: Awaited<ReturnType<CognitoAuth['signIn']>>;
    try {
      output = await action();
    } catch (error) {
      throw toSignInError(error);
    }
    return toStep(output);
  }

  return {
    async idToken() {
      const { tokens } = await auth.fetchAuthSession();
      return tokens?.idToken?.toString() ?? null;
    },
    signIn: (email, password) =>
      run(async () => {
        // 期限が切れた前のセッションが残っていると、サインインを断られる。
        await auth.signOut();
        return auth.signIn({ username: email, password });
      }),
    setNewPassword: (password) => run(() => auth.confirmSignIn({ challengeResponse: password })),
    signOut: () => auth.signOut(),
  };
}
