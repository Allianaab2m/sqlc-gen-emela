# sqlc-gen-emela

A [sqlc](https://sqlc.dev) plugin that generates Emela functions for SQL queries, on the `Sql`
effect of [x/sql](https://github.com/emela-lang/x/tree/main/sql). It is meant for Cloudflare D1
(`CloudflareD1` of x/platform-cloudflare), and works with any handler of `Sql`.

```yaml
version: "2"
plugins:
  - name: emela
    wasm:
      url: https://github.com/Allianaab2m/sqlc-gen-emela/releases/download/v0.1.0/sqlc-gen-emela.wasm
      sha256: <in the notes of the release>
sql:
  - engine: sqlite
    schema: migrations
    queries: sql/queries.sql
    codegen:
      - plugin: emela
        out: src/db
        options:
          filename: queries.emel # the default
          integer: Int           # or Int64
```

```sql
-- name: TodosByOwner :many
select id, title as todoTitle from todos where owner = ?;
```

```emela
pub type TodosByOwnerRow(id: Int, @key("todoTitle") todo_title: String) derive Decode

pub fn todos_by_owner(owner: String) -> List[TodosByOwnerRow]
  fails SqlError | DecodeErrors
  uses { Sql } {
  Sql.all("select id, title as todoTitle from todos where owner = ?", [owner.to_dynamic()])
}
```

## What is generated

| Command | Function |
|---|---|
| `:one` | `Option[<Name>Row]` through `Sql.first` |
| `:many` | `List[<Name>Row]` through `Sql.all` |
| `:exec` | `()` through `Sql.execute` |
| `:execrows` | `Int`, the rows changed, through `Sql.execute` |

Other commands, `sqlc.slice` and `sqlc.embed` are errors. The engine must be `sqlite`.

Types follow SQLite's type affinity as D1 gives values back:

| Declared type | Emela |
|---|---|
| contains `INT`, or `BOOLEAN` | `Int` (or `Int64` with `integer`); D1 gives a boolean as 0 or 1 |
| contains `CHAR`, `CLOB`, `TEXT`, `DATE` or `TIME`, or `JSON` | `String` |
| contains `BLOB` | `Bytes` |
| none | `Dynamic` |
| anything else (`REAL`, `NUMERIC`) | `Float` |

A nullable column or parameter is `Option`. D1 passes numbers as JavaScript numbers, so an integer
beyond 2^53 loses digits whichever type it has.

## Column names

A row is read by column name. sqlc gives SQLite's names in lowercase, while D1 names a column as
the statement writes it, so the plugin takes each name's spelling from the statement (its alias,
or the first place it is written, after `RETURNING` if there is one). A field is the name in
snake_case, with `@key` when that differs from the column: `dueAt` is `@key("dueAt") due_at`.

An expression without an alias (`count(*)`) is an error: name it with `as`. So is a name that two
columns share, as in a join; the row has only one of them.

`select *` is written out by sqlc in lowercase, so its fields are the lowercase names (`dueat`).
List the columns to keep their spelling.

## Developing

`make test` builds the plugin, runs the Go tests, checks that `example/` is up to date and
formatted, and runs its queries on SQLite with Bun. It needs `sqlc`, `emela` and `bun`.
