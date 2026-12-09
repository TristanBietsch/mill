-- want: M3004 5:32
-- `retry` is a table, not a count.
return {
  nodes = {
    a = { uses = "sh", retry = 3 },
  },
}
