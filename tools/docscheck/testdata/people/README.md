# Title

These are reported:

- [a file](docs/dev/README.md)
- [an anchor](docs/dev/README.md#records)
- [the folder](docs/dev)
- [the folder with a slash](docs/dev/)
- [from the root](/docs/dev/README.md)
- [another way](docs/../docs/dev/README.md)
- <a href="docs/dev/README.md">HTML</a>
- [a definition][dev]

[dev]: docs/dev/README.md

These are not:

- [the entry page](docs/README.md)
- [a name that starts the same](docs/dev-tools.md)
- `[code](docs/dev/README.md)` and docs/dev/README.md as text
- [another site](https://example.com/docs/dev/README.md)
