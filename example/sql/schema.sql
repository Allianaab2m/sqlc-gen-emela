create table todos (
  id integer primary key,
  owner text not null,
  title text not null,
  done boolean not null default 0,
  dueAt text,
  attachment blob,
  type text
);
