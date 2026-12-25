# Links that work

[file](docs/guide.md), [folder](docs), [folder](docs/), [root](/docs/guide.md), [up](docs/../README.md).
[anchor](docs/guide.md#使い方の要点), [encoded](docs/guide.md#%E4%BD%BF%E3%81%84%E6%96%B9%E3%81%AE%E8%A6%81%E7%82%B9).
[second](docs/guide.md#notes-1), [here](#links-that-work), [a id](docs/guide.md#by-id), [a name](docs/guide.md#by-name).
[title](docs/guide.md "a title"), [angle](<docs/with space.md>), [percent](docs/with%20space.md), [paren](docs/a_(b).md).
[line](docs/code.go#L1), [lines](docs/code.go#L1-L2), [source](docs/guide.md?plain=1#L3), [README](docs#folder).
[over
two lines](docs/guide.md), [![image](docs/pic.svg)](docs/guide.md#notes), [reference][Guide], [guide][], [guide].
<img src="docs/pic.svg" alt=""> <a href='docs/guide.md#notes'>html</a>
[site](https://example.com/missing.md#x), [http](http://example.com), [mail](mailto:nobody@example.com), <https://example.com/a>.
[case](docs/sub/testdata/data.md#data)

[guide]: docs/guide.md#notes "a title"

# Not links

`[code](missing.md)` and ``[code `with` ticks](missing.md)`` and \[escaped](missing.md) and [no link] (missing.md).
`[a][b]` and [^1] and [text](not a link.md).

```md
[fence](missing.md)
```

~~~
[fence](missing.md)
~~~

    [indented](missing.md)

- item

      [indented](missing.md)

  ```sh
  echo "[fence](missing.md)"
  ```

<!-- [comment](missing.md) <a href="missing.md">x</a>

[comment](missing.md) -->

| code | text |
|---|---|
| `[a](missing.md)` | [table](docs/guide.md) |

[^1]: A footnote with [a link](docs/guide.md).
