-- want: M3201 5:32
-- `retry` is a table, not a count.
return {
  nodes = {
    a = { uses = "sh", retry = 3 },
  },
}
