# MCP server

SnipKit can expose your snippets to AI agents via the [Model Context Protocol](https://modelcontextprotocol.io) (MCP).
`snipkit mcp` starts an MCP server which communicates over stdin/stdout. Agents can then search your snippets, look at
their parameters and get the final command with all parameters substituted – the same way `snipkit print` does.

All snippet managers which are configured in SnipKit are available via MCP.

## Setup

Add SnipKit as an MCP server to your agent. For [Claude Code](https://docs.anthropic.com/en/docs/claude-code):

```bash
claude mcp add snipkit -- snipkit mcp
```

Other MCP clients use a configuration similar to this one:

```json
{
  "mcpServers": {
    "snipkit": {
      "command": "snipkit",
      "args": ["mcp"]
    }
  }
}
```

If you don't use the default config file, pass it via the `--config` flag, e.g. `snipkit mcp --config /path/to/config.yaml`.

!!! info
    Stdout is reserved for the MCP protocol. SnipKit writes logs to stderr (or its log file) only.

## Tools

| Tool              | Description                                                                                         | Enabled by        |
|-------------------|-----------------------------------------------------------------------------------------------------|-------------------|
| `list_snippets`   | Lists snippets (ID, title, tags, language, manager, parameter names, peek purpose and risk). Optional filters: `tag`, `manager`, `limit`. | always |
| `search_snippets` | Case-insensitive search in title, tags and content. All words of the `query` must match.           | always            |
| `get_snippet`     | Full content plus parsed parameters (name, description, default, values, type), presets and peek. | always            |
| `peek_snippet`    | Describes a snippet without returning its content (see [Peek](#peek)).                              | always            |
| `render_snippet`  | Substitutes the parameters and returns the final command without executing it.                     | always            |
| `exec_snippet`    | Executes a snippet and returns stdout, stderr and the exit code.                                   | `mcp.allowExec`   |
| `save_snippet`    | Creates a new snippet.                                                                              | `mcp.allowWrite`  |
| `edit_snippet`    | Updates title and/or content of a snippet in place.                                                 | `mcp.allowWrite`  |
| `adapt_snippet`   | Adds or updates a named [preset](#presets) of parameter values.                                     | `mcp.allowWrite`  |
| `set_peek`        | Writes or updates the [peek](#peek) block of a snippet.                                             | `mcp.allowWrite`  |

Tools which are not enabled are not offered to the agent at all.

`render_snippet` and `exec_snippet` take the snippet `id`, an optional map of `values` and an optional `preset` name.
Values are resolved in this order: explicit `values`, then the values of the preset, then the default value of the
parameter. If a parameter has no value, the tool returns an error listing the missing parameters.

!!! warning "Passwords"
    Values of parameters with `Type: PASSWORD` are never returned as metadata (they are shown as `********`). Keep in
    mind that the rendered command itself contains the value, since this is what you asked for.

## Configuration

```yaml title="config.yaml"
version: 1.4.0
config:
  mcp:
    # If set to true, MCP clients may execute snippets via the exec_snippet tool. Default: false.
    allowExec: false
    # If set to true, MCP clients may create and modify snippets (save_snippet, edit_snippet, adapt_snippet). Only supported for the file system library. Default: false.
    allowWrite: false
    # If set to true, every snippet written via MCP is committed (only that file) if the library directory is a git work tree. Changes are never pushed. Default: false.
    gitCommit: false
```

### allowExec

Executing snippets is disabled by default. If you set `allowExec: true`, the `exec_snippet` tool becomes available.
Snippets are executed with the same shell as `snipkit exec` (shebang, `scripts.shell`, `$SHELL`, `/bin/bash`), but:

- no stdin is passed to the script,
- the script is killed after 60 seconds,
- stdout and stderr are each truncated after 64 KB (the result says if output was truncated),
- there is no confirmation prompt, even if `scripts.execConfirm` is enabled.

!!! danger
    With `allowExec: true`, an agent can run any of your snippets with any parameter values. Only enable it if you trust
    the agent and your MCP client asks for confirmation before tool calls.

### allowWrite

If set to `true`, agents can create and modify snippets. This is currently supported for the
[File System Library](../managers/fslibrary.md) only. Snippets of other managers are reported as read-only.

- New snippets are written to the library path selected by `assistantLibraryPathIndex`. The filename defaults to the
  title (e.g. `Prune Docker` → `prune-docker.sh`) and must match one of the configured `suffixRegex` entries.
- Existing files are never overwritten by `save_snippet`.
- Paths which would end up outside of the library directory (e.g. `../x.sh` or symlinks pointing elsewhere) are rejected.
- After each write, the parameters are parsed again and returned together with warnings for comments which look like
  parameter, preset or peek comments but cannot be parsed.
- The File System Library does not support tags.

### gitCommit

If your library directory is a git repository, set `gitCommit: true` to commit every write right away. SnipKit runs
`git add <file>` and `git commit -m "snipkit mcp: <action> <title>" -- <file>` in the directory of the snippet, so only
that file is committed – other staged changes are left alone. Your existing git identity and config are used; nothing is
ever pushed.

If the directory is not a git work tree or git fails (e.g. nothing changed), the snippet is still written and the tool
result contains `git.committed: false` together with the reason.

## Presets

A preset is a named set of parameter values which is stored in the snippet itself. This way, an agent can remember
"the values for the staging host" without copying the script:

```sh title="Example snippet with a preset"
# ${HOST} Name: Host
# ${USER} Name: User
# @preset staging Description: The staging machine
# @preset staging: HOST=staging.example.com, USER=deploy
ssh ${USER}@${HOST}
```

- Each preset consists of one or more `# @preset <name>: KEY=value, ...` lines and an optional
  `# @preset <name> Description: ...` line.
- Preset names may contain letters, digits, `.`, `_` and `-`.
- Values are separated by `,`. A comma inside a value needs to be escaped via `\,` (like pre-defined
  [values](../getting-started/parameters.md#pre-defined-values)). Surrounding whitespace is removed.
- `PASSWORD` parameters cannot be stored in presets.
- Preset lines are regular comments, so the script stays runnable. Like parameter comments, they are removed if
  `removeComments` is enabled or the parameter mode is `REPLACE`.

`adapt_snippet(id, preset_name, values, description?)` creates or replaces a preset. Use it via the `preset` argument
of `render_snippet` or `exec_snippet`.

## Peek

A peek is a short, structured description of a snippet. It allows an agent to understand what a script does and how
risky it is without reading the whole file. Like presets, it is stored as comments in the snippet:

```sh title="Example snippet with a peek block"
#!/bin/bash
# @peek summary: Creates a compressed archive of a directory. The archive is written next to the directory.
# @peek purpose: Back up a directory
# @peek use-when: Before risky changes to a directory
# @peek inputs: none beyond the parameters
# @peek effects: writes one .tar.gz file
# @peek risk: changes-system
# @peek requires: tar, gzip
# @peek outline: validate the directory
# @peek outline: create the archive
# @peek related: Restore backup
# @peek keywords: backup, tar, archive
# @peek hash: 3f1c2a9b7d04
# ${DIR} Name: Directory
tar czf "${DIR}.tar.gz" "${DIR}"
```

| Field      | Description                                                                 |
|------------|-----------------------------------------------------------------------------|
| `summary`  | 2-3 sentences describing the snippet.                                       |
| `purpose`  | One line: what the snippet does.                                            |
| `use-when` | When to reach for the snippet.                                              |
| `inputs`   | Arguments, environment variables or stdin beyond the `${VAR}` parameters.   |
| `effects`  | Files written, network calls, services touched – or `read-only`.            |
| `risk`     | One of `read-only`, `changes-system`, `destructive`.                        |
| `requires` | Required tools, hosts or operating system.                                  |
| `outline`  | Key sections or functions, one per line (may repeat).                       |
| `related`  | Titles of related snippets (comma-separated).                               |
| `keywords` | Keywords (comma-separated).                                                 |
| `hash`     | Hash of the file body the peek was written for (maintained by SnipKit).     |

`peek_snippet` returns these fields together with the parameters, presets, language, kind (`code`, `config` or
`document`), size, line count and – for the File System Library – the modification date. It never returns the script.

A peek is only valid for the exact file it was written for. The `hash` covers the whole file except the peek lines
themselves, the title header, blank lines and trailing whitespace – so any other change, including changed parameter or
preset comments, invalidates the peek. A peek which doesn't match the current file is **not used**: `peek_snippet` and
`get_snippet` return `"peek": null`, `list_snippets` and `search_snippets` omit its purpose and risk, and
`search_snippets` doesn't match its text. Instead, every result contains a `peek_status`:

| `peek_status`                                        | Meaning                                                  |
|------------------------------------------------------|----------------------------------------------------------|
| `current`                                            | The peek matches the file and is returned.               |
| `missing: call set_peek to describe the snippet`     | The snippet has no peek.                                 |
| `outdated: file changed since the peek was written`  | The file changed after the peek was written.             |
| `unverified: the peek has no hash`                   | The peek block has no `hash` line (e.g. written by hand). |

`set_peek` (requires `allowWrite`) writes the peek block and always stores the hash of the current file; omitted fields
are taken over from the existing block.
