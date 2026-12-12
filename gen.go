package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Allianaab2m/emelagen-go"
	"github.com/sqlc-dev/plugin-sdk-go/plugin"
)

// Options are the plugin options in sqlc.yaml (`codegen[].options`).
type Options struct {
	// Filename is the name of the generated file. Its module name follows from where `out`
	// puts it under `src/` (`src/db/queries.emel` is `Db.Queries`).
	Filename string `json:"filename"`
	// Integer is the Emela type of an integer column: "Int" (32 bits, the default) or "Int64".
	// D1 passes numbers as JavaScript numbers, so neither keeps more than 53 bits there.
	Integer string `json:"integer"`
}

func parseOptions(raw []byte) (Options, error) {
	opts := Options{Filename: "queries.emel", Integer: "Int"}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &opts); err != nil {
			return opts, fmt.Errorf("sqlc-gen-emela: options: %w", err)
		}
	}
	if opts.Integer != "Int" && opts.Integer != "Int64" {
		return opts, fmt.Errorf("sqlc-gen-emela: options: integer must be \"Int\" or \"Int64\", not %q", opts.Integer)
	}
	if !strings.HasSuffix(opts.Filename, ".emel") {
		return opts, fmt.Errorf("sqlc-gen-emela: options: filename must end in .emel, not %q", opts.Filename)
	}
	return opts, nil
}

func generate(_ context.Context, req *plugin.GenerateRequest) (*plugin.GenerateResponse, error) {
	opts, err := parseOptions(req.PluginOptions)
	if err != nil {
		return nil, err
	}
	if engine := req.Settings.GetEngine(); engine != "sqlite" {
		// x/sql takes `?` placeholders, and its handlers (D1, bun:sqlite) are SQLite.
		return nil, fmt.Errorf("sqlc-gen-emela: engine %q is not supported; use sqlite", engine)
	}
	g := &generator{opts: opts}
	var errs []string
	var groups []*group
	byFile := map[string]*group{}
	for _, q := range req.Queries {
		gq, err := g.query(q)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %s: %v", q.Filename, q.Name, err))
			continue
		}
		gr := byFile[q.Filename]
		if gr == nil {
			gr = &group{name: emelagen.Pascal(strings.TrimSuffix(baseName(q.Filename), ".sql"))}
			if gr.name == "" {
				errs = append(errs, fmt.Sprintf("%s: the name of the file gives no name for its effects", q.Filename))
				continue
			}
			byFile[q.Filename] = gr
			groups = append(groups, gr)
		}
		gr.queries = append(gr.queries, gq)
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("sqlc-gen-emela:\n  %s", strings.Join(errs, "\n  "))
	}

	var b strings.Builder
	b.WriteString(emelagen.Header("sqlc-gen-emela", "sqlc "+req.SqlcVersion) + "\n")
	b.WriteString(g.imports())
	for _, gr := range groups {
		for _, q := range gr.queries {
			if q.row != "" {
				b.WriteString("\n" + q.rowDecl)
			}
			b.WriteString("\n" + q.statementFn)
		}
		b.WriteString(gr.effects())
	}
	if g.usesDecode {
		b.WriteString(foldKeys)
	}
	return &plugin.GenerateResponse{
		Files: []*plugin.File{{Name: opts.Filename, Contents: []byte(b.String())}},
	}, nil
}

// foldKeys is the function that the handlers read rows through. sqlc gives the names of SQLite
// in lowercase, and SQLite names a column without `as` as its table declares it (`dueAt`), so
// the generator cannot know the spelling of every column. SQLite does not tell names apart by
// the case of ASCII letters, so a row is read with its names in lowercase.
const foldKeys = `
## A row with the names of its columns in lowercase, as the row types have them. A column without
## ` + "`as`" + ` is named as its table declares it, whatever the statement writes.
fn fold_keys(row: Dynamic) -> Dynamic {
  row match {
    Fields(columns) -> Fields(
      columns.fold(
        Map.empty(),
        |folded, name, value| folded.insert(name.to_ascii_lowercase(), value),
      ),
    )
    _ -> row
  }
}
`

// A group is the queries of one file. They become two effects, `<Name>Read` for the statements
// that only read and `<Name>Write` for the others, and a handler `Sql<Name>` of both that runs
// them on Sql. A file with only one kind has only that effect.
type group struct {
	name    string
	queries []*query
}

type query struct {
	name        string // the Emela name of the operation, `get_todo`
	sqlcName    string // `GetTodo`
	comments    []string
	params      []field
	ret         string // the result of the operation
	cmd         string
	row         string // the row type, for :one and :many
	rowDecl     string
	statementFn string
	write       bool
}

func (gr *group) effects() string {
	var b strings.Builder
	var impl []string
	for _, write := range []bool{false, true} {
		var ops []string
		for _, q := range gr.queries {
			if q.write == write {
				ops = append(ops, q.opDecl())
			}
		}
		if len(ops) == 0 {
			continue
		}
		name := gr.name + "Read"
		what := "only read"
		if write {
			name, what = gr.name+"Write", "write"
		}
		impl = append(impl, name)
		fmt.Fprintf(&b, "\n## The queries of %s that %s.\npub effect %s {\n%s}\n", gr.name, what, name, strings.Join(ops, ""))
	}
	fmt.Fprintf(&b, "\n## %s on Sql.\n", strings.Join(impl, " and "))
	b.WriteString("## A row that does not match its type is a defect: the schema has changed since the code was\n")
	b.WriteString("## generated.\n")
	fmt.Fprintf(&b, "pub handler Sql%s: %s {\n", gr.name, strings.Join(impl, " + "))
	for i, q := range gr.queries {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(q.opImpl())
	}
	b.WriteString("}\n")
	return b.String()
}

func (q *query) opDecl() string {
	var b strings.Builder
	b.WriteString(emelagen.Doc(strings.Join(q.comments, "\n"), "  "))
	var sig []string
	for _, p := range q.params {
		sig = append(sig, p.name+": "+p.typ)
	}
	tail := fmt.Sprintf(" -> %s fails SqlError\n", q.ret)
	one := fmt.Sprintf("  suspend fn %s(%s)", q.name, strings.Join(sig, ", "))
	if len(one)+len(tail)-1 <= width {
		b.WriteString(one + tail)
	} else {
		fmt.Fprintf(&b, "  suspend fn %s(\n    %s,\n  )%s", q.name, strings.Join(sig, ",\n    "), tail)
	}
	return b.String()
}

func (q *query) opImpl() string {
	var names []string
	for _, p := range q.params {
		names = append(names, p.name)
	}
	var b strings.Builder
	head := fmt.Sprintf("  suspend fn %s(%s) {\n", q.name, strings.Join(append(names, "resume"), ", "))
	if len(head) > width+1 {
		head = fmt.Sprintf("  suspend fn %s(\n    %s,\n  ) {\n", q.name, strings.Join(append(names, "resume"), ",\n    "))
	}
	b.WriteString(head)
	b.WriteString("    sql <- Sql\n")
	s := fmt.Sprintf("%s_statement(%s)", q.name, strings.Join(names, ", "))
	if line := "    statement = " + s; len(line) <= width {
		b.WriteString(line + "\n")
	} else {
		fmt.Fprintf(&b, "    statement = %s_statement(\n      %s,\n    )\n", q.name, strings.Join(names, ",\n      "))
	}
	switch q.cmd {
	case ":one", ":many":
		b.WriteString("    rows = sql.query(statement).map(fold_keys)\n")
		read := "rows.head().map(Decode.from_dynamic_all)"
		if q.cmd == ":many" {
			read = "rows.map(Decode.from_dynamic_all)"
		}
		fmt.Fprintf(&b, "    found: %s = %s escape {\n", q.ret, read)
		msg := fmt.Sprintf("\"%s gave rows that are not %s: #{errors}\"", q.sqlcName, q.row)
		if line := "      DecodeErrors(errors:) -> panic(" + msg + ")"; len(line) <= width {
			b.WriteString(line + "\n")
		} else {
			fmt.Fprintf(&b, "      DecodeErrors(errors:) -> panic(\n        %s,\n      )\n", msg)
		}
		b.WriteString("    }\n    resume(found)\n")
	case ":exec":
		b.WriteString("    sql.execute(statement)\n    resume(())\n")
	case ":execrows":
		b.WriteString("    resume(sql.execute(statement))\n")
	}
	b.WriteString("  }\n")
	return b.String()
}

type generator struct {
	opts Options
	// What the generated code uses, for its imports.
	usesDecode, usesBytes, usesDynamic bool
}

func (g *generator) imports() string {
	var lines []string
	if g.usesBytes {
		lines = append(lines, "import Std.Bytes.{Bytes}")
	}
	var dynamic []string
	if g.usesDynamic || g.usesDecode {
		dynamic = append(dynamic, "Dynamic")
	}
	if g.usesDecode {
		dynamic = append(dynamic, "Decode", "DecodeErrors", "Fields")
	}
	dynamic = append(dynamic, "Encode")
	lines = append(lines, "import Std.Dynamic.{"+strings.Join(dynamic, ", ")+"}")
	if g.usesDecode {
		lines = append(lines, "import Std.Map")
	}
	lines = append(lines, "import Sql", "import Sql.{Sql, SqlError, Statement}")
	return strings.Join(lines, "\n") + "\n"
}

type field struct {
	name string // the Emela name
	key  string // the column name, when it differs from name
	typ  string
}

func (g *generator) query(q *plugin.Query) (*query, error) {
	params, err := g.params(q.Params, q.Text)
	if err != nil {
		return nil, err
	}
	out := &query{
		name:     emelagen.Ident(emelagen.Snake(q.Name)),
		sqlcName: q.Name,
		comments: q.Comments,
		params:   params,
		cmd:      q.Cmd,
		write:    writes(q.Text),
	}
	switch q.Cmd {
	case ":one", ":many":
		out.row = q.Name + "Row"
		fields, err := g.columns(q.Columns, q.Text)
		if err != nil {
			return nil, err
		}
		g.usesDecode = true
		out.rowDecl = rowType(out.row, fields)
		out.ret = "Option[" + out.row + "]"
		if q.Cmd == ":many" {
			out.ret = "List[" + out.row + "]"
		}
	case ":exec":
		out.ret = "()"
	case ":execrows":
		out.ret = "Int"
	default:
		return nil, fmt.Errorf("%s is not supported (use :one, :many, :exec or :execrows)", q.Cmd)
	}

	var b strings.Builder
	b.WriteString(emelagen.Doc(strings.Join(q.Comments, "\n"), ""))
	if len(q.Comments) == 0 {
		fmt.Fprintf(&b, "## The statement of %s.\n", q.Name)
	}
	var sig, args []string
	for _, p := range params {
		sig = append(sig, p.name+": "+p.typ)
		if p.typ == "Dynamic" {
			args = append(args, p.name)
		} else {
			args = append(args, p.name+".to_dynamic()")
		}
	}
	head := fmt.Sprintf("pub fn %s_statement(%s) -> Statement {", out.name, strings.Join(sig, ", "))
	if len(head) > width {
		head = fmt.Sprintf("pub fn %s_statement(\n  %s,\n) -> Statement {", out.name, strings.Join(sig, ",\n  "))
	}
	fmt.Fprintf(&b, "%s\n  %s\n}\n", head, statementExpr(q.Text, args))
	out.statementFn = b.String()
	return out, nil
}

func (g *generator) params(ps []*plugin.Parameter, text string) ([]field, error) {
	seen := map[string]bool{}
	var out []field
	for _, p := range ps {
		c := p.Column
		if c.GetIsSqlcSlice() {
			return nil, fmt.Errorf("sqlc.slice is not supported")
		}
		spelled := c.GetName()
		if w, ok := firstWord(words(text), spelled); ok {
			spelled = w.text
		}
		name := emelagen.Snake(spelled)
		if name == "" {
			name = fmt.Sprintf("arg%d", p.Number)
		}
		name = emelagen.Ident(name)
		for base, i := name, 2; seen[name]; i++ {
			name = fmt.Sprintf("%s_%d", base, i)
		}
		seen[name] = true
		out = append(out, field{name: name, typ: g.typeOf(c)})
	}
	return out, nil
}

// columns names the fields of a row. A row is read by column name in lowercase (fold_keys), so
// each column needs a distinct name in lowercase; a field whose Emela name differs from it
// carries @key. The Emela name follows the spelling of the statement, `due_at` for `dueAt`.
func (g *generator) columns(cs []*plugin.Column, text string) ([]field, error) {
	seen := map[string]bool{}
	var out []field
	for i, c := range cs {
		if c.EmbedTable != nil {
			return nil, fmt.Errorf("sqlc.embed is not supported")
		}
		spelled, ok := columnKey(text, c.Name)
		if !ok {
			return nil, fmt.Errorf("column %d (%q) is not a column or an alias written in the statement; name it with `as`", i+1, c.Name)
		}
		key := strings.ToLower(spelled)
		if seen[key] {
			return nil, fmt.Errorf("two columns are named %q; the row has only one of them, so name one with `as`", spelled)
		}
		seen[key] = true
		f := field{name: emelagen.Ident(emelagen.Snake(spelled)), typ: g.typeOf(c)}
		if f.name != key {
			f.key = key
		}
		out = append(out, f)
	}
	return out, nil
}

// width is the line width of `emela fmt`; the generated code is laid out as it lays it out.
const width = 100

// statementExpr is `Statement(text: ..., params: [...])`, on one line if it fits, and otherwise
// with each argument on a line of its own.
func statementExpr(text string, args []string) string {
	list := "[" + strings.Join(args, ", ") + "]"
	lit := emelagen.Multiline(strings.TrimSpace(text), "    ")
	if !strings.Contains(lit, "\n") {
		one := fmt.Sprintf("  Statement(text: %s, params: %s)", lit, list)
		if len(one) <= width {
			return strings.TrimPrefix(one, "  ")
		}
	}
	if len("    params: "+list+",") > width {
		list = "[\n      " + strings.Join(args, ",\n      ") + ",\n    ]"
	}
	return fmt.Sprintf("Statement(\n    text: %s,\n    params: %s,\n  )", lit, list)
}

// writes tells whether a statement may change the database: it starts with a word other than
// SELECT, VALUES and WITH, or it starts with WITH and has INSERT, UPDATE, DELETE or REPLACE.
func writes(text string) bool {
	ws := words(text)
	if len(ws) == 0 {
		return true
	}
	switch strings.ToLower(ws[0].text) {
	case "select", "values":
		return false
	case "with":
		for _, w := range ws[1:] {
			switch strings.ToLower(w.text) {
			case "insert", "update", "delete", "replace":
				return true
			}
		}
		return false
	}
	return true
}

func baseName(path string) string {
	if i := strings.LastIndexAny(path, "/\\"); i >= 0 {
		return path[i+1:]
	}
	return path
}

func rowType(name string, fields []field) string {
	var parts []string
	for _, f := range fields {
		s := f.name + ": " + f.typ
		if f.key != "" {
			s = fmt.Sprintf("@key(%s) %s", emelagen.String(f.key), s)
		}
		parts = append(parts, s)
	}
	head := fmt.Sprintf("pub type %s(%s)", name, strings.Join(parts, ", "))
	if len(head+" derive Decode") <= width {
		return head + " derive Decode\n"
	}
	if len(head) <= width {
		return head + "\n  derive Decode\n"
	}
	return fmt.Sprintf("pub type %s(\n  %s,\n) derive Decode\n", name, strings.Join(parts, ",\n  "))
}

// typeOf maps a column to an Emela type by SQLite's rules of type affinity, as D1 gives the
// values back: a boolean is 0 or 1 (so Int), and a date or a time is text.
func (g *generator) typeOf(c *plugin.Column) string {
	t := g.baseType(strings.ToLower(c.GetType().GetName()))
	if t != "Dynamic" && !c.NotNull {
		t = "Option[" + t + "]"
	}
	return t
}

func (g *generator) baseType(t string) string {
	switch {
	case t == "" || t == "any":
		g.usesDynamic = true
		return "Dynamic"
	case strings.Contains(t, "int"), t == "bool", t == "boolean":
		return g.opts.Integer
	case strings.Contains(t, "char"), strings.Contains(t, "clob"), strings.Contains(t, "text"),
		strings.Contains(t, "date"), strings.Contains(t, "time"), t == "json":
		return "String"
	case strings.Contains(t, "blob"):
		g.usesBytes = true
		return "Bytes"
	default:
		// REAL, FLOAT, DOUBLE and NUMERIC.
		return "Float"
	}
}

// A word of a statement: an identifier, a quoted identifier, or a keyword, outside string
// literals and comments.
type word struct {
	text    string
	afterAs bool // the previous word is `as`
	call    bool // the next character other than a space is `(`
}

// words splits a statement into words.
func words(text string) []word {
	var out []word
	isIdent := func(c byte) bool {
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
	}
	push := func(t string, end int) {
		w := word{text: t}
		if n := len(out); n > 0 && strings.EqualFold(out[n-1].text, "as") {
			w.afterAs = true
		}
		rest := strings.TrimLeft(text[end:], " \t\r\n")
		w.call = strings.HasPrefix(rest, "(")
		out = append(out, w)
	}
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case c == '\'':
			j := i + 1
			for j < len(text) && !(text[j] == '\'' && (j+1 >= len(text) || text[j+1] != '\'')) {
				if text[j] == '\'' {
					j++
				}
				j++
			}
			i = j + 1
		case c == '-' && i+1 < len(text) && text[i+1] == '-':
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case c == '"' || c == '`' || c == '[':
			end := map[byte]byte{'"': '"', '`': '`', '[': ']'}[c]
			j := strings.IndexByte(text[i+1:], end)
			if j < 0 {
				return out
			}
			push(text[i+1:i+1+j], i+2+j)
			i += j + 2
		case isIdent(c):
			j := i
			for j < len(text) && isIdent(text[j]) {
				j++
			}
			push(text[i:j], j)
			i = j
		default:
			i++
		}
	}
	return out
}

// firstWord is the first word that is `name` in any case, and not a call.
func firstWord(ws []word, name string) (word, bool) {
	for _, w := range ws {
		if strings.EqualFold(w.text, name) && !w.call {
			return w, true
		}
	}
	return word{}, false
}

// columnKey is the spelling in the statement of the column sqlc calls `name`, for the name of
// its field: an alias if one is `name`, and otherwise the first word that is `name`, after
// RETURNING if the statement has it. An expression without an alias is named by its text
// (`count(*)`), which sqlc does not give, so it has none.
func columnKey(text, name string) (string, bool) {
	ws := words(text)
	for i, w := range ws {
		if strings.EqualFold(w.text, "returning") {
			ws = ws[i+1:]
			break
		}
	}
	for _, w := range ws {
		if w.afterAs && strings.EqualFold(w.text, name) {
			return w.text, true
		}
	}
	w, ok := firstWord(ws, name)
	return w.text, ok
}
