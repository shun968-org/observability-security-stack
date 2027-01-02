import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './App';
import { setTokenProvider } from './api/client';
import { createCognitoSession } from './features/auth/session';
import './styles.css';

const root = document.getElementById('root');
if (!root) {
  throw new Error('root 要素が見つかりません');
}

// ビルド時に環境変数で渡す(scripts/deploy-web.sh)。どちらも秘密ではない。
const session = createCognitoSession({
  userPoolId: import.meta.env.VITE_COGNITO_USER_POOL_ID,
  clientId: import.meta.env.VITE_COGNITO_CLIENT_ID,
});
setTokenProvider(session.idToken);

createRoot(root).render(
  <StrictMode>
    <App session={session} />
  </StrictMode>,
);
