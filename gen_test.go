package main

import "testing"

func TestSnakeCase(t *testing.T) {
	for in, want := range map[string]string{
		"GetTodo":    "get_todo",
		"dueAt":      "due_at",
		"HTTPStatus": "http_status",
		"todo_id":    "todo_id",
		"user2Name":  "user2_name",
		"2fa":        "c_2fa",
		"due at":     "due_at",
	} {
		if got := snakeCase(in); got != want {
			t.Errorf("snakeCase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestColumnKey(t *testing.T) {
	cases := []struct {
		text, name, want string
		ok               bool
	}{
		{"select dueAt from todos", "dueat", "dueAt", true},
		{"select title as todoTitle from todos", "todotitle", "todoTitle", true},
		{"select DUEAT from todos where dueAt = ?", "dueat", "DUEAT", true},
		{`select "dueAt" from todos`, "dueat", "dueAt", true},
		{"select count(*) from todos", "count", "", false},
		{"select count(*) as count from todos", "count", "count", true},
		{"select 'dueAt' as x, dueat from todos", "dueat", "dueat", true},
		{"insert into todos (dueAt) values (?) returning DUEAT", "dueat", "DUEAT", true},
		{"select id -- dueAt\nfrom todos", "dueat", "", false},
	}
	for _, c := range cases {
		got, ok := columnKey(c.text, c.name)
		if got != c.want || ok != c.ok {
			t.Errorf("columnKey(%q, %q) = %q, %v, want %q, %v", c.text, c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestSqlLiteral(t *testing.T) {
	if got := sqlLiteral(`select "a" from t where x = '#{y}'`, "    "); got != `"select \"a\" from t where x = '\#{y}'"` {
		t.Errorf("one line: %s", got)
	}
	want := "\"\"\"\n    select a\n\n    from t\n    \"\"\""
	if got := sqlLiteral("select a\n\nfrom t", "    "); got != want {
		t.Errorf("lines:\n%s\nwant\n%s", got, want)
	}
}
