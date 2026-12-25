# 10. 未確認のこと（M4 などに回すもの）

- **docker の全部（M4）:**
  - 起動の窓がないことの前提（Docker が host の port を、`docker port` の前から持つ）。
  - 運転中・終了の窓の長さ。
  - host の port の持ち主（Linux の `docker-proxy`、Docker Desktop の backend）。
  - socket の bind mount（A5）。
  - この調査では、本物の Docker を動かしていない。
- hub が MCP host の sandbox の中で動くときに、`/proc`、`proc_info` を読めるか（M4）。
- macOS で、他人のソケットが見えないのが、OS の制限かこのセッションの sandbox か（A1c の可否）。
- macOS の amd64 とほかの版での offset。macOS の別のユーザーとの bind の共存。
- 本物の github-mcp-server を exec で起動したときに、A1b の確認が通ること（M4 の exec の E2E で一緒に見られる）。
- 直した形（A1b'）の組み込みと、場面の当て直し。特に、Linux の `SO_REUSEPORT` の試しを hub の流れで使う形（ready のときと接続ごと）、その費用、macOS の再確認での `soi_options`、自己試験、session leader の確認。
- G'（子が ready の後に `SO_REUSEPORT` を立てる）は、レビュー役だけが実測した。調査者は再現していない。
- A1d、A4、A6、A8 は PoC をしていない。
- Linux の `sock_diag` で、接続ごとの費用を下げられるか。
- Linux の別 uid の組で、子がふつうのユーザーの場合。
