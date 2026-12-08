# Peekdown

A Markdown reader with a native UI, built on [mygo](https://github.com/egoist/mygo). It opens `.md` and `.markdown` files in tabs on Windows, macOS and Linux.

![Peekdown with tabs, the files sidebar and a rendered document](docs/screenshot.png)

## Features

- GitHub Flavored Markdown, with tables, task lists, footnotes, highlighted code blocks and Mermaid diagrams.
- Embedded HTML keeps its readable parts and prunes script and other unsafe tags; images resolve relative paths.
- Inertia scrolling, a reading-progress bar and text zoom from 50% to 300%; a centered or full-width reading column.
- Tabs, drag selection, in-document search with regex, an outline and a file tree.
- Links open in the browser or scroll to the heading; auto refresh reloads a file when it changes on disk and keeps your place.
- Themes follow the system or a light/dark choice; English and 简体中文 interfaces.

## Install

Grab an installer or archive from [Releases](https://github.com/windedge/peekdown/releases), or via Scoop. The NSIS installer registers the `.md`/`.markdown` file associations, the Scoop zip does not; run `Peekdown.exe --register` once to add them yourself:

```sh
scoop bucket add ladle https://github.com/windedge/ladle-bucket
scoop install ladle/peekdown
```

## Keyboard shortcuts

| Shortcut | Action |
| --- | --- |
| `Ctrl+O`, `Ctrl+W`, `Ctrl+F4` | Open a file, close the current tab |
| `Ctrl+Tab`, `Ctrl+Shift+Tab` | Next tab, previous tab |
| `Ctrl+C`, `Ctrl+A` | Copy selection, select all |
| `Ctrl+F`, `F3`, `Shift+F3`, `Esc` | Find, next match, previous match, close the search bar |
| `Ctrl+Home`, `Ctrl+End` | Scroll to the top, the bottom |
| `Ctrl+B`, `Ctrl+Shift+E` | Toggle the outline sidebar, the files sidebar |
| `F5`, `Ctrl+R` | Reread the document from disk |
| `Ctrl+=`, `Ctrl+-`, `Ctrl+0` | Zoom in, zoom out, reset to 100% |
| `Ctrl+,`, `Ctrl+Q` | Settings, quit |
| Right-click | On the document: Copy, Select All, Find, Refresh, Reveal in Sidebar, Open in File Manager, Copy Path; on a tab: the same plus Copy File Path and close it, the others, or all |

## Limitations

- Mermaid CJK labels are font-injected on Windows only; Linux shows both the menu bar and the in-window menu button; tables wider than the reading column are cut off (code and diagrams scroll sideways); frontmatter card text copies but is not mouse-selectable; open failures log without a toast.

## Build from source

```sh
go tool mygo dev    # run it (Go 1.27.3+, no WebView2, no C compiler)
go test ./...       # test it
go tool mygo build  # build it; lands in build/<os>-<arch>/
```

Windows release builds add `-tags mygo_noinspector` and `-ldflags "-s -w -H=windowsgui -X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageFileExtensions=md,markdown"` so file arguments open tabs; a plain `go build` ignores them. See [docs/release.md](docs/release.md).

## Configuration

Settings live in `settings.json` in the app's data directory: `%AppData%\Peekdown` on Windows, `~/Library/Application Support/Peekdown` on macOS, `~/.config/Peekdown` on Linux. The Rust version's `config.toml` is not read or migrated.

## License

MIT. See [LICENSE](LICENSE).
