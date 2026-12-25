# 5. M1 以降で足すもの

- `op inject` を使うと決めた場合の、モックの対応（T3）。
- （`kind = "docker"` 用の偽の `docker` コマンドは、M1 で足した。§6）
- SSE を小出しに流す tool（hub が応答をバッファしないことのテスト用）。いまの `echo_headers` は、1つの event を返して閉じるだけ。
- hub 自身もテスト用バイナリの起動し直しで動かす場合は、`TestMain` の中で `fakeupstream.RunIfChild()` と hub 用の hook を呼ぶ順番を決める。
- `exec` 方式で hub が port を選んで upstream に渡す場合、選んでから upstream が bind するまでの間に、ほかのプロセスに port を取られることがある。偽 upstream の `--port 0` は使えない（本物にない仕組み）。
