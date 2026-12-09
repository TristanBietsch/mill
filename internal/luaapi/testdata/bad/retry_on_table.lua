-- want: M3004 5:39
-- retry.on is a matcher or a list, not a table of named keys.
return {
  nodes = {
    a = { uses = "sh", retry = { on = { a = 1 } } },
  },
}
