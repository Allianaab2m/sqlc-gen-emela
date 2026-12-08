-- name: GetTodo :one
-- One todo by its id.
select * from todos where id = ?;

-- name: TodosByOwner :many
select id, title, done
from todos
where owner = sqlc.arg(owner) and done = sqlc.arg(done)
order by id;

-- name: CountTodos :one
select count(*) as total from todos where owner = ?;

-- name: CreateTodo :exec
insert into todos (owner, title, dueAt) values (?, ?, ?);

-- name: DeleteDone :execrows
delete from todos where owner = ? and done = 1;

-- name: DueOf :one
select dueAt, title as todoTitle from todos where id = ?;

-- name: UpdateEverything :exec
update todos set owner = ?, title = ?, done = ?, dueAt = ?, attachment = ?, type = ? where id = ?;
