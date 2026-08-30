<p align="center">
  <img src="images/icon.png" alt="Arandu" width="140" height="140">
</p>

<h1 align="center">Arandu for Visual Studio Code</h1>

<p align="center">Go to Definition for Arandu view and component references, native Run and Debug, Project Map, and Doctor.</p>

<p align="center">
<a href="https://github.com/arandu-io/vscode-arandu/actions/workflows/ci.yml"><img src="https://github.com/arandu-io/vscode-arandu/actions/workflows/ci.yml/badge.svg" alt="Build Status"></a>
<a href="https://github.com/arandu-io/vscode-arandu/releases"><img src="https://img.shields.io/github/v/release/arandu-io/vscode-arandu?label=version" alt="Latest Version"></a>
<a href="LICENSE.md"><img src="https://img.shields.io/github/license/arandu-io/vscode-arandu" alt="License"></a>
</p>

## Installation

Install the current Aru CLI first:

```bash
brew install arandu-io/tap/aru
```

The release process attaches a reproducible `arandu-*.vsix` to every
[GitHub release](https://github.com/arandu-io/vscode-arandu/releases). Download
it and install it from VS Code with **Extensions: Install from VSIX**, or run:

```bash
code --install-extension arandu-*.vsix
```

## Preview

The extension owns `.kyse.go` files and supplies Kyse syntax highlighting,
comment and indentation rules, and snippets for complete views, layouts,
control flow, composition, CSRF, and both interpolation forms. Its language
client connects to `aru lsp` for completion, diagnostics, and Go to Definition (F12)
for Arandu view and component references in Kyse and view references inside Go.
Ordinary Go symbols remain with the Go extension and `gopls`.

The Arandu activity container has two native views. Project Map starts with the
active-project selector, then shows application features, HTTP, database,
views, async, console, native capabilities, community modules, and diagnostics;
located items open at their source line. Development exposes visible actions to
select the project, use native Run and Debug, start, stop, or restart `aru dev`,
run Doctor immediately, and configure the Aru executable. Run and Debug reuses
the Go debugger and runs an explicit `aru view:build` prelaunch task.

Doctor findings for the selected project also appear in VS Code Problems, with
stale findings cleared on every refresh. Doctor runs when the extension starts
and, with debounce, after relevant files in that project are saved.

The map also refreshes from its toolbar. `Arandu: Start Development Server`,
`Stop`, and `Restart` run `aru dev` in a dedicated terminal only after an
explicit command; the extension never runs migrations, seeders, or generators
automatically. `Arandu: Run Aru Command…` exposes common inspection, database,
and generator tasks for the selected project with the required confirmations.

## Aru discovery

Open a trusted local workspace containing one or more `arandu.toml` files. The
extension discovers projects nested below every filesystem workspace folder. A
single project is selected automatically; when several exist, choose one from
the Project Map row or either view toolbar. The choice is remembered for that
workspace and becomes the single root for the language server, Project Map,
Doctor, file watcher, Development terminal, Run and Debug, visible Aru and Homebrew tasks.

For the selected project, the adapter resolves `aru` in this order:

1. The workspace setting `arandu.aru.path`.
2. `PATH`.
3. `/opt/homebrew/bin/aru` (Apple Silicon Homebrew).
4. `/usr/local/bin/aru` (Intel Homebrew).

Use `Arandu: Configure Aru Path` when the executable lives elsewhere. The
status bar reports language-server startup, readiness, failures, and whether
the development server is running. Untrusted or virtual workspaces never
start an Aru process.

The extension checks the official stable Aru release at most once every 24
hours. When the installed CLI is older, the status bar and one version-specific
warning offer **Update with Homebrew**. Choosing it runs `brew upgrade
arandu-io/tap/aru` as a visible VS Code task; dismissing the warning suppresses
it for that release, and the extension never updates the CLI automatically.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). CI runs the same Go contracts and VSIX
allowlist documented there.

## Security Vulnerabilities

Please review [our security policy](SECURITY.md). Never open a public issue for
a vulnerability.

## License

Open-sourced software licensed under the [MIT license](LICENSE.md).
