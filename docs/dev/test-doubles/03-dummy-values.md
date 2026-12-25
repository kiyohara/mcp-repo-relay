# 3. ダミーの値の決まり

代役に入れる値と、テストで upstream に送る値の決まり。

1. **本物の secret を入れない。** fixture、`OP_MOCK_VALUE__*`、`ExpectedAuthorization` に入れるのは偽の値だけ。E2E 用 PAT は 1Password だけに置き、E2E は本物の `op` で読む（README §10 の D19）。
2. **ダミーの token は、`github_pat_dummy` で始まる短い文字列にする**（例: `github_pat_dummy`、`github_pat_dummyA1`）。
   - GitHub の token の形式でない値（`dummy-token` など）は、本物の upstream が 400 で拒否する。偽 upstream も同じ検査をする。
   - `ghp_` で始まる値と16進40桁の値は使わない。本物は、この形の token で GitHub に scope を取りに行く（§2.3 の注意）。`github_pat_`、`gho_`、`ghs_` で始まる値では取りに行かない（レビューでの実測。`ghu_` は確かめていない）。偽 upstream だけを相手にする限りどの形でも害はないが、同じ値を本物に送っても安全なように、最初から `github_pat_` に揃える。
   - 本物の token の長さにしない（secret の検出に掛からないように、短くしておく）。
3. **例外は `TestAuthorizationFormat` だけ。** 形式の規則そのものを固定するテストなので、`ghp_...`、`gho_...`、16進40桁（連番の `0123456789abcdef...`。古い形式は 40 桁でないと通らないので、短くできない）などの値を含む。この表の値は、偽 upstream にだけ送る。本物に送るときは §2.3 の決まりに従う。
4. 値は、ログ、エラーメッセージ、呼び出しの記録に出さない（ダミーでも、本物と同じ扱いにしておく）。
