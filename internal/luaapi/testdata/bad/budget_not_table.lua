-- want: M3004 4:25
-- `budget` is a table, not a count.
return {
  pipeline = { budget = 5 },
  nodes = { a = { uses = "sh" } },
}
