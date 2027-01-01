package auth

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

// oidcHeader は、ALB が付ける x-amzn-oidc-data と同じ形の JWT を作る。
// 署名は検証しないので、中身は適当でよい。
func oidcHeader(email string) string {
	payload, _ := json.Marshal(map[string]string{"email": email})
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

func TestEmailFromOIDCHeader(t *testing.T) {
	// パディング付きの base64url でもペイロードを読める。
	payload := base64.URLEncoding.EncodeToString([]byte(`{"email":"User@Example.com"}`))
	email, err := emailFromOIDCHeader("aaa." + payload + ".ccc")
	if err != nil {
		t.Fatalf("パディング付きでも読めるはず: %v", err)
	}
	if email != "user@example.com" {
		t.Fatalf("email は小文字にそろえるはず: got %q", email)
	}
}

func TestResolveEmail(t *testing.T) {
	cases := []struct {
		name     string
		header   string
		devEmail string
		want     string
		wantErr  bool
	}{
		{
			name:     "ヘッダがあればヘッダを使う",
			header:   oidcHeader("Header@Example.com"),
			devEmail: "dev@example.com",
			want:     "header@example.com",
		},
		{
			name:     "ヘッダが壊れていれば devEmail があってもエラー",
			header:   "not-a-jwt",
			devEmail: "dev@example.com",
			wantErr:  true,
		},
		{
			name:     "ヘッダがなく devEmail があれば devEmail を使う",
			devEmail: "Dev@Example.com",
			want:     "dev@example.com",
		},
		{
			name:    "どちらもなければエラー",
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			got, err := resolveEmail(tc.header, tc.devEmail)

			// Assert
			if tc.wantErr {
				if err == nil {
					t.Fatalf("エラーになるはず: got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("エラーにならないはず: %v", err)
			}
			if got != tc.want {
				t.Fatalf("email が違う: got %q want %q", got, tc.want)
			}
		})
	}
}
