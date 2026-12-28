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

With only `languages` the level is `data`, and Conduit does not ask before it uses the plugin.

| Field | Rules |
|---|---|
| `id` | the short name of the language, like `todo` |
| `name` | the name that the editor shows |
| `extensions` | with the dot. The longest one wins: `.blade.php` before `.php` |
| `filenames` | whole names, exactly as written, like `Justfile`. `extensions` or `filenames` is required |
| `grammar` | a `.json` file in the folder. The XML and YAML formats do not work |
| `scope_name` | the `scopeName` of the grammar |
| `comments` | optional: `line`, like `"//"`, and `block`, like `["/*", "*/"]`. The comment shortcut uses them |
| `brackets` | optional: pairs that the editor matches. Pairs longer than one character are ignored |

A plugin wins over a language that Conduit already has.

## Colors

Conduit chooses the colors, a plugin only names the parts of the text. A longer scope wins over a shorter one, and what
comes after it does not matter: `keyword.control.todo` is a `keyword`. A scope outside this table stays plain text, for
example `variable.parameter`.

| Color | Scopes |
|---|---|
| comment | `comment` |
| keyword | `keyword`, `storage`, `keyword.operator.word`, `variable.language` |
| operator | `keyword.operator`, `punctuation.separator.key-value` |
| string | `string`, `markup.inline.raw`, `markup.raw`, `markup.inserted` |
| escape | `constant.character.escape`, `string.regexp`, `constant.other.symbol` |
| constant | `constant`, `support.constant`, `entity.other.attribute-name`, `keyword.other.unit` |
| function | `entity.name.function`, `support.function`, `markup.underline.link` |
| type | `entity.name.type`, `entity.name.class`, `entity.name.namespace`, `entity.other.inherited-class`, `support.type`, `support.class` |
| property | `variable.other.property`, `variable.other.member`, `support.type.property-name`, `meta.object-literal.key`, `entity.name.tag`, `markup.deleted` |
| heading | `markup.heading`, `entity.name.section` |
| bold, italic | `markup.bold`, `markup.italic` |
| error | `invalid` |
| plain, inside a string | `meta.embedded`, `meta.template.expression`, `meta.interpolation` |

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
        "install_hint": "brew install zls"
      }
    ]
  }
}
```

| Field | Rules |
|---|---|
| `language_id` | the name of the language in the protocol of the server |
| `command` | the program, without a path. A server inside the plugin folder needs the level `trusted-process` |
| `args` | optional, for example `["--stdio"]` |
| `extensions`, `filenames` | the files for this server, as in `languages` |
| `install_hint` | optional: only the command that installs the program. Conduit shows it with a button for copying |

One plugin can have both `languages` and `language_servers`. It then needs the higher level of the two.
