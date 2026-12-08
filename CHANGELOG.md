# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [0.3.1] - 2026-12-08

Fixed text selection across links: the highlight now covers link text and the prose after it instead of dropping between links. Long-running sessions no longer leak link handles, the register test no longer rewrites the real markdown file associations, and the readme was rewritten with a screenshot.

## [0.3.0] - 2026-11-30

v0.3.0 rewrites Peekdown in Go on mygo's native UI, replacing the Rust/GPUI app. It adds ten accent themes with light and dark variants, a right-side outline panel, a rebuilt settings page and title bar, and a file tree, and it makes text selection and link clicks land where they are drawn, including across links. Reading workflows match Rust v0.2.0, and long sessions no longer slow down.

The entries below describe the Rust implementation, kept for history.

## [0.2.0] - 2026-07-21

Fixed window state restoration when closing while maximized, copying only the selected text, scroll memory and idle CPU regressions, Mermaid memory use, diagram layout, outline flicker, and scroll position when diagrams finish rendering.

## [0.1.0] - 2026-06-14

First release of the Rust implementation: fast startup, tabs, GFM rendering, syntax highlighting, Mermaid diagrams, embedded HTML, frontmatter, outline and file explorer sidebars, in-document search, appearance settings, file watching, single-instance IPC, Windows file association, welcome screen, and TOML configuration.
