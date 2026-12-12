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

Each file of queries becomes two effects and a handler of both. For `todos.sql`:

```sql
-- name: TodosByOwner :many
select id, title as todoTitle from todos where owner = ?;

-- name: CreateTodo :exec
insert into todos (owner, title) values (?, ?);
```

```emela
pub type TodosByOwnerRow(id: Int, @key("todoTitle") todo_title: String) derive Decode

pub fn todos_by_owner_statement(owner: String) -> Statement { ... }
pub fn create_todo_statement(owner: String, title: String) -> Statement { ... }

pub effect TodosRead {
  suspend fn todos_by_owner(owner: String) -> List[TodosByOwnerRow] fails SqlError
}

pub effect TodosWrite {
  suspend fn create_todo(owner: String, title: String) -> () fails SqlError
}

pub handler SqlTodos: TodosRead + TodosWrite { ... }
```

A function that only reads says so, and calling an operation of `TodosWrite` from it is a compile
error:

```emela
fn titles(owner: String) -> List[String] fails SqlError uses { TodosRead } {
  todos <- TodosRead
  todos.todos_by_owner(owner).map(|t| t.todo_title)
}

layer Db {
  CloudflareD1(binding: "DB")
  SqlTodos
}
```

## What is generated

For each query:

- a function `<name>_statement` that gives its Statement. D1 has no Transaction, so statements
  that must take effect together go to `Sql.batch` built from these
- for `:one` and `:many`, the row type `<Name>Row`
- an operation of `<File>Read` if the statement only reads (it starts with SELECT or VALUES, or
  with WITH and has no INSERT, UPDATE, DELETE or REPLACE), and of `<File>Write` otherwise. A file
  with only one kind has only that effect

| Command | Operation returns |
|---|---|
| `:one` | `Option[<Name>Row]` |
| `:many` | `List[<Name>Row]` |
| `:exec` | `()` |
| `:execrows` | `Int`, the rows changed |

Every operation fails with `SqlError`. `Sql<File>` runs them on Sql, which a handler of x/sql
provides where `Sql<File>` is opened. A row that does not decode as its type is a defect, not an
error: it means the schema changed since the code was generated.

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

A row is read by column name. SQLite (and D1) names a column with `as` by its alias, and a
column without one as its table declares it, whatever the statement writes: `select dueat` gives
`dueAt`. sqlc gives every name in lowercase, the table's too, so the handlers read each row with
its names in lowercase; SQLite does not tell names apart by the case of ASCII letters.

A field is the name as the statement spells it, in snake_case, with `@key` when that differs from
the name in lowercase: `select dueAt` gives `@key("dueat") due_at`. `select *` is written out by
sqlc in lowercase, so its fields are the lowercase names (`dueat`). List the columns to have
fields in snake_case.

An expression without an alias (`count(*)`) is an error: name it with `as`. So is a name that two
columns share, as in a join; the row has only one of them.

## Developing

`make test` builds the plugin, runs the Go tests, checks that `example/` is up to date and
formatted, and runs its queries on SQLite with Bun. It needs `sqlc`, `emela` and `bun`.
