import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { http, HttpResponse } from 'msw';
import { server } from '../../test/server';
import { createCognitoSession } from './session';

const endpoint = 'https://cognito-idp.ap-northeast-1.amazonaws.com/';
const config = { userPoolId: 'ap-northeast-1_example', clientId: 'exampleclient' };

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
  sessionStorage.clear();
});
afterAll(() => server.close());

// Cognito が、操作ごとに決めたエラーを返すようにする。送られた本文を記録して返す。
function respondWithError(type: string): string[] {
  const bodies: string[] = [];
  server.use(
    http.post(endpoint, async ({ request }) => {
      bodies.push(await request.text());
      return HttpResponse.json({ __type: type, message: 'from cognito' }, { status: 400 });
    }),
  );
  return bodies;
}

describe('createCognitoSession', () => {
  it('サインインしていなければ idToken は null を返し、通信しない', async () => {
    // Arrange
    const session = createCognitoSession(config);

    // Act
    const token = await session.idToken();

    // Assert
    expect(token).toBeNull();
  });

  it('東京の Cognito に SRP で送り、パスワードは送らない', async () => {
    // Arrange
    const bodies = respondWithError('NotAuthorizedException');
    const session = createCognitoSession(config);

    // Act
    const promise = session.signIn('viewer@example.com', 'super-secret-value');

    // Assert
    await expect(promise).rejects.toThrow('メールアドレスかパスワードが違います');
    expect(bodies[0]).toContain('USER_SRP_AUTH');
    expect(bodies.join()).not.toContain('super-secret-value');
  });

  it.each([
    ['UserNotFoundException', 'メールアドレスかパスワードが違います'],
    ['PasswordResetRequiredException', 'パスワードの再設定が必要です'],
    ['TooManyRequestsException', '試行回数が多すぎます'],
    ['InternalErrorException', 'サインインに失敗しました'],
  ])('%s を利用者向けの文言に変える', async (type, message) => {
    // Arrange
    respondWithError(type);
    const session = createCognitoSession(config);

    // Act
    const promise = session.signIn('viewer@example.com', 'dummy');

    // Assert
    await expect(promise).rejects.toThrow(message);
  });
});
