import '@testing-library/jest-dom/vitest';
import { cleanup } from '@testing-library/react';
import { afterEach, beforeEach } from 'vitest';
import { setTokenProvider } from '../api/client';

// 既定ではサインイン済みとして API を呼ぶ。
beforeEach(() => {
  setTokenProvider(() => Promise.resolve('test-token'));
});

// 各テストの後に DOM を片付ける。
afterEach(() => {
  cleanup();
});
