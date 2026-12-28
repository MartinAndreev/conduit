# Languages

Colors come from a TextMate grammar in JSON, the format of VS Code.

```json file=plugin.json
{
  "schema_version": 2,
  "id": "acme.todo",
  "name": "Todo files",
  "version": "1.0.0",
  "execution": "data",
  "contributes": {
    "languages": [
      {
        "id": "todo",
        "name": "Todo",
        "extensions": [".todo"],
        "filenames": ["TODO"],
        "grammar": "todo.tmLanguage.json",
        "scope_name": "source.todo",
        "comments": { "line": "#" },
        "brackets": [["(", ")"]]
      }
    ]
  }
}
```

```json file=todo.tmLanguage.json
{
  "scopeName": "source.todo",
  "patterns": [
    { "name": "comment.line.todo", "match": "#.*$" },
    { "name": "keyword.control.todo", "match": "\\b(TODO|DONE)\\b" },
    { "name": "string.quoted.todo", "match": "\"[^\"]*\"" }
  ]
}
```

- `scope_name` has to be the `scopeName` of the grammar.
- Use the usual scopes: `comment`, `string`, `constant.numeric`, `keyword`, `entity.name.function`, `entity.name.type`,
  `variable`. Conduit gives them its colors.
- With only `languages` the level is `data`, and Conduit does not ask before it uses the plugin.

## Language server

A server gives completion, errors and "go to definition". The user installs it.

```json file=server/plugin.json
{
  "schema_version": 2,
  "id": "acme.zig",
  "name": "Zig server",
  "version": "1.0.0",
  "execution": "declarative",
  "contributes": {
    "language_servers": [
      {
        "language_id": "zig",
        "command": "zls",
        "extensions": [".zig"],
        "install_hint": "Install zls, for example with: brew install zls"
      }
    ]
  }
}
```

Name the program without a path. A server inside the plugin folder needs the level `trusted-process`.
