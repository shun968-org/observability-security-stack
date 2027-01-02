// ログアウトのボタン。画面遷移を伴う POST で /logout を呼ぶ。
// GET のリンクにすると、別のサイトに置かれたリンクや画像からログアウトさせられる(ADR-0016)。
export function LogoutButton() {
  return (
    <form method="post" action="/logout">
      <button type="submit" className="logout-button">
        ログアウト
      </button>
    </form>
  );
}
