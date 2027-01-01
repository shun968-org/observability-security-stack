// ローカル疑似 ALB 用の njs モジュール。
// oauth2-proxy が認証したユーザーの email から、本番の ALB が付ける x-amzn-oidc-data と
// 同じ形の署名なし JWT(ヘッダ.ペイロード.)を作る。アプリはペイロードの email だけを見る。

function base64url(text) {
    return Buffer.from(text, "utf8")
        .toString("base64")
        .replace(/\+/g, "-")
        .replace(/\//g, "_")
        .replace(/=+$/, "");
}

function oidcData(r) {
    const email = (r.variables.auth_email || "").trim().toLowerCase();
    if (!email) {
        return "";
    }
    const header = base64url(JSON.stringify({ alg: "none", typ: "JWT" }));
    const payload = base64url(JSON.stringify({ email: email, sub: "local-" + email }));
    return header + "." + payload + ".";
}

export default { oidcData };
