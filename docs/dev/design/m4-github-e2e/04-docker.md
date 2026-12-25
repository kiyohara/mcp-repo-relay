# 4. Docker

## 4.1 Docker Desktop から GitHub API（R7、N8）

- E2E（S1）が通れば、Docker Desktop のコンテナから GitHub API に届き、`docker_args` が要らないことが分かる（D24 のまま）。cloud で要った `--network host`、`HTTPS_PROXY`、CA bundle は付けない（README §11-8 の、Docker の bridge network の箇条）。
- 記録: `run.txt` の Docker Desktop の版。通らなかったときは、3.5 の表の順（1 → 1a → 0）で、最初に GitHub に届く呼び出し（1a の `get`、または 0 の一覧）で失敗するはず（`tools/list` は GitHub に届かずに答えうる【推測】）。その行の結果の分類と HTTP の3桁を記録する（§3.10。生のログは記録に取り込まず、ユーザーが自分の画面で見る）。そのとき D24 を変えるかは、ユーザーが決める（変えれば README §10 に新しい D）。

## 4.2 port の窓の前提（R8。#32、#33。D52、D74）

**注（2026-12-23）: 測った（[results/m4.md](../results/m4.md) の §2.2）。ユーザーの決定は README §10 の D105。** 下と §12.2 の「ユーザーが決める」「docker の窓への手を決める」は、これで済んだ（勧めは中立のまま。手は、いまは入れず、設計を M5 の前の候補として残す）。

- 手順は、手順書 §3（#32、#33）のまま。使う image は `golang:1.26.11` と、その中で作る小さな server だけで、token も github-mcp-server の image も使わない。この手順で進めてよいかは J1 の 1c、Linux の列は J8。
- S1 で、本物の github-mcp-server のコンテナについても1つだけ見る: E2E の hub が動いている間に（§3.7 の追加の段の (1)。後片づけの前）、ユーザーが `docker port <コンテナ> 8082/tcp` の port を `lsof -nP -iTCP:<p> -sTCP:LISTEN` で見て、持ち主のプロセスの名前を記録する（#32 の 4 と同じ見方。手順書 §3 の材料）。
- 勧め（exec か docker か。D74）は、#32、#33 の結果を見てからユーザーが決める（§12.2）。このメモは、結果ごとの読み方だけを書く。**この測り方から言えることは狭い:**
  - #33 の `bound` − `end` が正なのは、「1 ms おきの bind の試しが、`end` より前に通らなかった」という結果で、窓がないことの証明ではない（1 ms より短い窓は見逃しうる）。言えるのは「この間隔では捉えなかった」まで。
  - #33 の d（server だけが listener を閉じる）で比べる相手は `end` でなく、kill の `sent`（手順書 #33 の d の行）。
  - #32 は、起動の前（2）だけでなく、server が答えるようになった後（3）、`SO_REUSEPORT` を立てた形（`rp`）、逆の向き（5。先に持った port を公開する）も見る。どれか1つでも bind が通れば、その場面の窓がありうる。`rp` だけが通るなら、同じ uid の相手が隣に並べる見込み（手順書 #32 の想定）。
  - 「docker は exec と同じか、それより狭い」は、この結果だけからは決まらない（exec の窓は D52 の読みで、同じ測り方で測っていない）。結果は、場面ごとに「捉えた / この間隔では捉えなかった」を並べてユーザーに渡し、勧めはユーザーが決める。
  - 窓を捉えたら、README §7 の「docker 方式の port」の行と D52 を直し、docker の窓への手を決める（手順書 §3 の最後の箇条のとおり）。

## 4.3 本物の github-mcp-server を exec で（R11。#38。J6 の決定 E1 の形）

- D13 で、バイナリはホストに入れない。代わりに、github-mcp-server の image の中で、linux 向けに作った relay（静的なバイナリ）を動かし、relay が hub を、hub が exec で `/server/github-mcp-server http --listen-host 127.0.0.1 --port ${port}` を起動する。
- image は distroless で shell がなく、`ENTRYPOINT` は `/server/github-mcp-server`【読んだ: 調査メモ §2.2（実測）。v2.3.0 の `Dockerfile` の外の要約とも合う】。最後の段の base が `gcr.io/distroless/base-debian12` であることと、`USER` がない（root で動く）ことは【推測。外の要約だけによる。S2 の始めに `docker image inspect` の `Config`（`Entrypoint`、`User`）で確かめる】。shell がないので、`--entrypoint` に relay を指す。
- 形（下書き。S2 で確かめながら直す）: `docker run --rm -i --pull=never --network container:<隔離の入れ物> --tmpfs /tmp --entrypoint /relay -v <linux の relay>:/relay:ro -v <定義のフォルダ>:/repo/.config/mcp-repo-relay:ro -e HOME=/tmp -e XDG_STATE_HOME=/tmp/state -e E2E_DUMMY_TOKEN <digest> github --root /repo`。定義は exec の形（`command = "/server/github-mcp-server"`、`args` は README §5.2 の exec の例）で、`[secrets]` は `env:E2E_DUMMY_TOKEN`（値は `github_pat_dummy` で始まる短いもの）。stdin に `initialize`、`notifications/initialized`、`tools/list` を送り、16 tool が返ることと、hub の行に持ち主の確認の失敗（`upstream_not_verified` と D64 の固定の行）がないことを見る。tool は呼ばない（外向きのない network なので、呼んでも外には出ない）。
- **順（本物を起動する前に、隔離を確かめる）:** relay は stdin を読み始めると同時に hub の起動を始め、hub は ready の HTTP の要求を upstream に送る。それで、本物のコンテナを起動した後では、「本物に何かを送る前」の確かめにならない（stdin の `initialize` を待たせても足りない）。次の順にする:
  1. 外向きのない network namespace を、先に用意する: `golang:1.26.11` を `--network none` で、何もしない形（`sleep`）で起動する（「隔離の入れ物」。`-p` が要らないので使える。test-doubles §2.3 の形）。
  2. その入れ物に `--network container:<隔離の入れ物>` で `golang:1.26.11` の側車を付けて、3つとも確かめる: `/proc/net/route` に経路がないこと、`/proc/net/if_inet6` に `lo` だけがあること（IPv6）、TEST-NET-1 への `curl` がすぐに接続の失敗（exit 7）で終わること（timeout なら止まっていない）。1つでも通らなければ、本物は起動しない。
  3. 通ったら、同じ namespace に（`--network container:<隔離の入れ物>`）、上の形で本物のコンテナを起動する。
  4. 終わったら、本物のコンテナ（`--rm`）、側車、隔離の入れ物を消す（名前は手順書の決まりの接頭辞）。
- linux の relay は `dev` コンテナで `GOOS=linux` で作る（`bin/` の下。Mac の Docker Desktop の arm64 なら `GOARCH=arm64`）。固定の digest が linux/amd64 と linux/arm64 を持つ multi-arch の index であることは、調査メモ §7 に記録がある【読んだ】。distroless の image の中で、静的な relay と hub が動くか（`/tmp` の tmpfs、root で動くこと）は、別の未確認【推測】（§16.3）。
- 確かめられるのは Linux の確認（`/proc`）だけ。macOS の確認（`proc_info`）は、偽 upstream の exec のテストと #34 に残る。
- このメモの作業では、image の中身を `docker image inspect` でも見ていない。

## 4.4 偽の `docker` と本物の差、kill -9、`stop`（#17〜#31、#57、#58）

- #17〜#28（Docker の CLI の挙動）は、全部 S2 で行う（ほかの回には回さない）。主に `golang:1.26.11` で行う。github-mcp-server の image が要る行は、`-p` の要らない形なら `--network none` で行う。`-p` が要る形は、同じ CLI の挙動を `golang:1.26.11` で見る形に替え、替えられなければ「未実施」と理由を記録する（token を送らないので、外向きの例外は要らない）。
- #29〜#31 は、本物の github-mcp-server の image を hub から動かす。J1 の決定（1b を R にする）で、ダミーの token をやめて、S1 の E2E の環境（本物の PAT）で行う（§3.7）。#57、#58 は、E2E の後に、S1 の中で、使い捨ての git の repo で、手順書 §6 のとおりに行う（§3.7、§11.1）。#31 は E2E が一部を兼ねる（ready、`tools/list` の 16 tool、止めた後にコンテナが残らない）。手順書の #31 は、前景の hub を SIGINT で止めたときの終了コード 0 まで見るので、E2E の `stop` での代わりは部分の確かめ。SIGINT と終了コードは、端末の前景の hub で #31 を行う場合だけ見られる（§0.8）。部分の確かめで #31 を済んだと数えるかは、受け入れの条件に関わるので J12 で決める。
- 本物で見るもの（M1 §11.2 と test-doubles §6.5 の「確かめていない」）: kill -9 の後に `docker run` の CLI が残るか（#57。`ps` の `docker CLI pid <pid> exists` / `does not exist`）、`--rm` のコンテナが `stop` の後に消えるまでの時間（#58）、`rm -f` が自動の削除と重なって 0 以外になるか（hub の終了コード 4 と、ログの `docker rm -f did not confirm` の行）、ready の前の転送が接続をすぐ閉じるか（E2E の起動の `hub.log` で、ready までの試行の誤りの分類を、ユーザーが自分の画面で見る。記録には分類の名前だけを写す。§3.10）。
- 違いが見つかれば、P6 で偽の `docker`、テスト、test-doubles §6.5 を直す。
