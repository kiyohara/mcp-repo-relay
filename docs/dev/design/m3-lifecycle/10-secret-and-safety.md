# 10. secret と安全

## 10.1 他人のものに触らない

- O-1 が土台（§2.2）。`ps`、`stop`、`logs`、`doctor` は、記録にある相手に、存在を確かめる signal 0 のほかの signal を送らず、何も消さない。`stop` が hub に止まってもらうのは `/_relay/stop` だけ（U2）。`doctor` の Docker のコマンドは `docker ps` と `docker image inspect` だけ。
- 記録は、§3.1 の形の決まりを通ったものだけを使う。断ったものは使わず、ファイルも残す（Y10 では名前を変えて残す）。

## 10.2 出してよいもの、いけないもの

- いまの決まりは変えない: hub は、upstream が決められる HTTP のバイト列とそれを引用するエラーの文言を、自分が書くものに出さない（D34）。upstream の子の stdout と stderr は別の扱いで、解決した secret を伏せてから `hub.log` に入る（D34 の後半）。relay が作る JSON-RPC の error は D71。
- 運用コマンドが自分で書くもの（表、行、error）は、relay と同じ形の決まりに従う: `[inject.*]` の値、`args`、`env:` の名前、hub か upstream が決められるバイト列（health の文字列のうち決まった値でないもの、`docker` の生の出力、`.rejected` の中身）、外の package の error の文言を出さない（固定の分類と型の名前だけ）。`logs` だけは `hub.log` の行そのものを出すもので、既定と `--raw` の決まりは §7.4（〔Y8 = (b)〕）。
- **表示する欄の形:** パス、server 名、記録の値、`config.Error` の行（キーの名前を含みうる）は、1行の固定の形の中に置き、制御文字と改行を逃がす（Go の `%q` の形）。`%q` は行の形を守るだけで、値を隠さない。出してよい値を選ぶのは、上の決まり。キーの名前と image 名は出してよい（README §7）。
- `docker ps` の出力は、§3.1 の形に合う名前と ID だけを使い、出力そのものは出さない（合わない行は数だけ）。
- **`hub.log` は、secret が出ないことを保証しない:** upstream の出力を伏せる仕組みは、解決した secret と同じバイト列だけを伏せ、8 バイトより短い値は伏せない【読: `internal/secret/redactor.go`】。形を変えた値、config に直に書いた token、Go の runtime の出力、`op` の診断（`reading a secret failed` の行の `detail` の欄）も入りうる。`logs` が既定で何を出すかは Y8（〔Y8 = (b)〕。§7.4）。
- `doctor` が出す値は、見つけた実行ファイルのパス、config のパス、server 名、image 名、キーの名前と、§5.4 と §7.5 が出すもの（決まった状態の語、数、pid、記録のコンテナ名、`hub.log` の大きさ）。
