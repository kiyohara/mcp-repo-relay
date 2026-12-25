# M2: exec の upstream の listener の持ち主の確認（D53）の設計メモ

README §10 の D53（2026-12-01。ユーザーの決定）を実装するための基準。exec 方式の upstream の port の窓（README §7 の「exec 方式の port」）を、listener の持ち主の確認で閉じる。M2 の最初の PR（§9 の分け方では、続けて入れる2本の O1、O2。CI の検査を足す O0 は別に置く）になる。`docs/design/m1-hub.md`（以下「M1 のメモ」）と同じく、実装のワーカーとレビュー役は、§5 の宣言と規則を package 間の契約として扱う。
