# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

The Go rewrite on mygo's native UI. The reading features of the Rust implementation are being ported; see the [rewrite map](https://github.com/windedge/peekdown/issues/1).

### ✨ New Feature

- In-document search supports plain text and regex, a case toggle, a hit counter, Enter/F3 and Shift+Enter/Shift+F3 navigation, Esc to close, and at most 10000 matches (e6e07aa)
- Dropping Markdown files on the window opens them as tabs while other file types are skipped (7275a28)
- Relative images resolve against the document's directory and draw once loaded, with the description shown until then (4876258)
- The layout setting caps the reading column at 900 DIPs in centered mode or follows the window in full-width mode, and the saved sidebar tab is restored at startup (1c715a9)
- Mermaid diagrams cover flowcharts, sequence, pie and other types with light and dark themes that follow the app, 2x high-DPI rendering, an LRU cache shared across tabs, CJK system fonts, and a source fallback with a red error line on syntax errors (6a0e9c8)
- Embedded HTML blocks render as semantic tables, images, rules, code, headings and paragraphs with safe inline styles, a whitelist that strips scripts and forms, and a text fallback for unknown tags (5423cf4)
- Auto refresh watches every open file and reloads in place when another app writes it, keeping the reading position, dropping search hits, and letting the settings switch and Save control the watcher (5df29d2)
- The Edit menu copies the selected text to the clipboard or selects the whole document through the reader's own selection model (5df29d2)
- Explorer settings choose whether the file pane starts at the document's directory or the nearest project root and how entries sort by name or time in either direction with directories first (5df29d2)
- Math syntax stays literal, so $$...$$, \(...\) and \[...\] remain searchable and selectable text as in the Rust reader, and unmapped blocks fall back to their source lines (95ef5a3)
- The Rust reader's remaining shortcuts are all available as menu items and keys, including Ctrl+Home/End, F5 and Ctrl+R refresh, Ctrl+F4 tab close, Ctrl+B outline and Ctrl+Shift+E files sidebar (ed1ee06)
- Text zoom scales only the document, stepping by 5 percent between 50 and 300 with Ctrl+=, Ctrl++ and Ctrl+-, resetting with Ctrl+0, and reporting the level in the status bar without touching settings.json (ed1ee06)
- The document area's context menu offers Copy, Select All, Find, Refresh, Reveal in Sidebar, Open in File Manager and Copy Path wherever the click landed, and the tab menu also opens the file in the system file manager on Windows, macOS and Linux (ed1ee06)
- The Files sidebar is a real tree with in-place expand and collapse, cached directory listings, an expanded set kept for the session, Markdown-only entries, and support for Explorer Root, Explorer Sort and project root markers (ed1ee06)
- Links follow the Rust reader: http, https and mailto open in the system browser, anchors and outline entries scroll to their heading while the outline tracks the reader, and unsafe schemes such as javascript: do nothing (ed1ee06)
- Every code block has a copy button that keeps source newlines and indentation intact and confirms with Copied for two seconds, while long lines scroll sideways above the bottom bar instead of wrapping (1c715a9)
- Tables draw a full grid with a tinted header and per-column alignment from the delimiter row, and oversized tables split into 64-row slices that repeat the header so thousand-row tables stay scrollable (1c715a9)
- Typography settings apply to body and code fonts and scale headings, tables, code and diagrams with the text, inline code draws on the same background as fenced code blocks, and search floats over the document instead of pushing it down (1c715a9)
- Ten mojian accent palettes drive the window gradient, controls and code highlights through 20 color tokens, with a picker in the title bar (ae7099f, 7958ed1)
- A right-side outline panel follows the reading position and opens and closes with an animation (3409c4a, bcd60ca)
- Copying a selection preserves its original Markdown source syntax (4ff4e89)
- Wheel flicks coast with inertia scrolling (42612ef)
- The file tree gains a sort menu and tabs show file badges (944ca61, adb354f)
- English and Simplified Chinese interface catalogs ship with mygo i18n wiring (63d93e3)
- An FPS readout can be toggled to check rendering speed (37a013b)
- A --register flag installs the Windows file association from a portable copy (5fa72da)
- Reading progress, jump buttons and a remembered sidebar width make long documents easier to navigate (30ad3a2)
- Settings expose scroll speed and inertia, project root markers and interface language (4d88986)

### 🔧 Improvement

- The native window and a headless tester make it possible to test the view without opening a window (faa7b2c)
- App metadata sets the identifier com.windedge.peekdown, version 0.3.0, and the .md and .markdown file associations (bdb3dfc)
- CI runs on Windows, macOS and Linux, and the release workflow attaches the Windows archive and installer plus the macOS app and disk image to v* tags (28ec7d0)
- Reopening a file already in a tab focuses that tab instead of duplicating it, and closing tabs returns a large document's memory to the OS in one scavenger run per batch (f7ebe88)
- Mermaid diagrams wider than the reading column show a danger panel and scroll sideways (c2997e4)
- Settings and the title bar use two-pane navigation with an embedded theme grid, a single close button and reordered controls (7e696e2, 94ec8a6, 4a89d74)
- Heading weights follow the Rust typography ladder (accf949)
- Table column widths are cached across frames (e86a23b)
- mygo is upgraded to v0.9.1 (a8e4848)
- File tree expansion is kept for the session instead of being saved in settings.json, so the tree starts collapsed after a restart.
- Inline code chips use the fenced code block background in both light and dark themes, so both read as the same kind of content.

### 🐛 Fix

- Long sessions no longer slow down as link handles accumulate across rebuilt frames.
- Switching documents and reloading now releases image, mermaid bitmap and row handle caches.
- A wrapped list item's bullet or number stays beside its first line instead of its middle lines (7275a28)
- Repeated headers in split tables no longer map to another slice's run, so search and selection highlight the right characters (63fbbd0)
- Rows keep clearance on the right and the scrollbar hugs the window edge, so the overlay bar no longer covers the document's last characters (002c30e)
- Long code lines stay inside their panel's horizontal scroll instead of being cut off at the edge (1c715a9)
- Table cells follow the delimiter row's alignment and rows and columns draw grid lines instead of always reading left with no rules (834220b)
- Links are hit-tested with the renderer's recorded rectangles and show a hand cursor and hover tooltip (94684dc)
- Inertia keeps gliding through layout re-anchoring and tolerates float drift when scrolling upward (1147ce6, fe99712)
- Outline and anchor jumps align the target heading with the top of the reading area (1ed1e5a)
- Directory links and non-Markdown local links open in the system file manager (c8bd146)
- The Windows file association matches the Rust app and repairs itself after the Rust installer runs (207ca0f, 9d22d5e)
- Project root detection follows the Rust VCS marker semantics (f1b61c6)
- Divider repainting covers every column under the window tint (fc0abad)
- List item body text keeps the body font size (eb19fd0)
- Path handling and tests work across Windows, macOS and Linux (4e05ac1)
- The file tree no longer stats the disk every frame: same-file checks are memoized while the explorer root stays unchanged, removing per-frame NTFS file id lookups.

### 📦 Other

- The Go module is scaffolded on mygo with the CLI pinned as a tool in go.mod (977ea57e, a9cc28e)
- A Scoop manifest template and release notes ship with the release (c73ea3c)
- Local debug and screenshot artifacts are ignored in .gitignore (92afe75)

The entries below describe the Rust implementation, kept for history.

## [0.2.0] - 2026-07-21

Fixed window state restoration when closing while maximized, copying only the selected text, scroll memory and idle CPU regressions, Mermaid memory use, diagram layout, outline flicker, and scroll position when diagrams finish rendering.

## [0.1.0] - 2026-06-14

First release of the Rust implementation: fast startup, tabs, GFM rendering, syntax highlighting, Mermaid diagrams, embedded HTML, frontmatter, outline and file explorer sidebars, in-document search, appearance settings, file watching, single-instance IPC, Windows file association, welcome screen, and TOML configuration.
